package transfer

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/store"
)

// Converter turns an export from another service into CompleteExport.
// Options holds the form fields the importer asked for (usernames, URLs, ...).
// MaxFileSize is the largest import file. A Ryot export of a big library is a
// few tens of MB; the whole file is held in memory while it is converted.
const MaxFileSize = 64 << 20

type Converter interface {
	Name() string    // id, e.g. "anilist"
	Fields() []Field // what the user must provide
	Convert(ctx context.Context, opts map[string]string, file io.Reader) (CompleteExport, error)
}

type Field struct {
	Name     string // form name
	Label    string // i18n key
	Type     string // text | password | url | file
	Required bool
}

// Jobs runs imports one at a time per user, in a goroutine that ends with the import.
type Jobs struct {
	Store      *store.Store
	Log        *slog.Logger
	Converters map[string]Converter
	// FillDetails fetches full details for imported partial works. Optional.
	FillDetails func(ctx context.Context, metadataID string)
	mu          sync.Mutex
	running     map[string]bool
}

func (j *Jobs) Register(cs ...Converter) {
	if j.Converters == nil {
		j.Converters = map[string]Converter{}
	}
	for _, c := range cs {
		j.Converters[c.Name()] = c
	}
}

func (j *Jobs) Names() []string {
	var out []string
	for n := range j.Converters {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

var ErrBusy = fmt.Errorf("an import is already running")

// Start begins an import. The file content is read before Start returns.
func (j *Jobs) Start(userID, source string, opts map[string]string, file io.Reader) (string, error) {
	c, ok := j.Converters[source]
	if !ok {
		return "", fmt.Errorf("unknown import source %q", source)
	}
	j.mu.Lock()
	if j.running == nil {
		j.running = map[string]bool{}
	}
	if j.running[userID] {
		j.mu.Unlock()
		return "", ErrBusy
	}
	j.running[userID] = true
	j.mu.Unlock()

	var data []byte
	if file != nil {
		var err error
		data, err = io.ReadAll(io.LimitReader(file, MaxFileSize))
		if err != nil {
			j.done(userID)
			return "", err
		}
	}
	id := db.NewID("imp")
	ctx := context.Background()
	if _, err := j.Store.DB.ExecContext(ctx, `INSERT INTO import_report(id, user_id, source) VALUES (?,?,?)`, id, userID, source); err != nil {
		j.done(userID)
		return "", err
	}
	go func() {
		defer j.done(userID)
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Hour)
		defer cancel()
		var rd io.Reader
		if data != nil {
			rd = bytesReader(data)
		}
		res, err := j.safeRun(ctx, c, userID, opts, rd)
		details := map[string]any{"result": res}
		ok := err == nil
		if err != nil {
			details["error"] = err.Error()
			j.Log.Warn("import failed", "source", source, "err", err)
		}
		b, _ := json.Marshal(details)
		j.Store.DB.ExecContext(context.Background(), `UPDATE import_report SET finished_on = ?, was_success = ?, details = ? WHERE id = ?`, db.Now(), ok, string(b), id)
	}()
	return id, nil
}

// safeRun turns a panic in a converter (a file it did not expect) into a
// failed import instead of a crashed server.
func (j *Jobs) safeRun(ctx context.Context, c Converter, userID string, opts map[string]string, rd io.Reader) (res Result, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("the importer could not read this file: %v", p)
		}
	}()
	return j.run(ctx, c, userID, opts, rd)
}

func (j *Jobs) run(ctx context.Context, c Converter, userID string, opts map[string]string, rd io.Reader) (Result, error) {
	exp, err := c.Convert(ctx, opts, rd)
	if err != nil {
		return Result{}, err
	}
	res, err := Apply(ctx, j.Store, userID, exp)
	if err != nil || j.FillDetails == nil {
		return res, err
	}
	// Fetch full details slowly so providers are not flooded.
	rows, err := j.Store.DB.QueryContext(ctx, `SELECT m.id FROM metadata m JOIN user_to_entity ue ON ue.entity_id = m.id AND ue.entity_lot = 'metadata'
		WHERE ue.user_id = ? AND m.is_partial = 1`, userID)
	if err != nil {
		return res, nil
	}
	var ids []string
	for rows.Next() {
		var id string
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		j.FillDetails(ctx, id)
		time.Sleep(700 * time.Millisecond)
	}
	return res, nil
}

func (j *Jobs) done(userID string) {
	j.mu.Lock()
	delete(j.running, userID)
	j.mu.Unlock()
}

func (j *Jobs) Running(userID string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.running[userID]
}

type Report struct {
	ID         string
	Source     string
	StartedOn  string
	FinishedOn string
	Success    *bool
	Result     Result
	Error      string
}

func (j *Jobs) Reports(ctx context.Context, userID string) ([]Report, error) {
	rows, err := j.Store.DB.QueryContext(ctx, `SELECT id, source, started_on, coalesce(finished_on,''), was_success, details FROM import_report
		WHERE user_id = ? ORDER BY started_on DESC LIMIT 20`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Report
	for rows.Next() {
		var r Report
		var details string
		rows.Scan(&r.ID, &r.Source, &r.StartedOn, &r.FinishedOn, &r.Success, &details)
		var d struct {
			Result Result `json:"result"`
			Error  string `json:"error"`
		}
		json.Unmarshal([]byte(details), &d)
		r.Result, r.Error = d.Result, d.Error
		out = append(out, r)
	}
	return out, rows.Err()
}

// GenericJSON imports a Ryot or ikki export.
type GenericJSON struct{}

func (GenericJSON) Name() string { return "generic_json" }
func (GenericJSON) Fields() []Field {
	return []Field{{Name: "file", Label: "import.file", Type: "file", Required: true}}
}
func (GenericJSON) Convert(ctx context.Context, _ map[string]string, file io.Reader) (CompleteExport, error) {
	var exp CompleteExport
	if file == nil {
		return exp, fmt.Errorf("no file")
	}
	err := json.NewDecoder(file).Decode(&exp)
	return exp, err
}
