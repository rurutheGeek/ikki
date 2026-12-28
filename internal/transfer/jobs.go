package transfer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rurutheGeek/ikki/internal/db"
	"github.com/rurutheGeek/ikki/internal/providers/common"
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
	added      map[string]Converter // by plugins
	// FillDetails fetches full details for imported partial works. Optional.
	FillDetails func(ctx context.Context, metadataID string) error
	// Released fetches a work again to see how much of it is out. Optional.
	Released func(ctx context.Context, metadataID string) error
	// NewWorks looks for new works of a person somebody follows. Optional.
	NewWorks  func(ctx context.Context, personID string) error
	lookingAt atomic.Bool         // the people just followed are about to be looked at
	sleep     func(time.Duration) // tests replace the waiting
	filling   sync.Mutex          // one work at a time, whoever asks for it
	nudged    atomic.Bool         // a fill is about to start
	mu        sync.Mutex
	running   map[string]bool
}

func (j *Jobs) Register(cs ...Converter) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.Converters == nil {
		j.Converters = map[string]Converter{}
	}
	for _, c := range cs {
		j.Converters[c.Name()] = c
	}
}

// Replace offers exactly these importers, when the keys they need change.
func (j *Jobs) Replace(cs ...Converter) {
	m := map[string]Converter{}
	for _, c := range cs {
		m[c.Name()] = c
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.Converters = m
}

// SetAdded replaces the importers of plugins.
func (j *Jobs) SetAdded(cs ...Converter) {
	m := map[string]Converter{}
	for _, c := range cs {
		m[c.Name()] = c
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.added = m
}

// Lookup returns the importer of that name, if it is offered now.
func (j *Jobs) Lookup(name string) (Converter, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	c, ok := j.Converters[name]
	if !ok {
		c, ok = j.added[name]
	}
	return c, ok
}

func (j *Jobs) Names() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []string
	for n := range j.Converters {
		out = append(out, n)
	}
	for n := range j.added {
		if _, own := j.Converters[n]; !own {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

var ErrBusy = fmt.Errorf("an import is already running")

// Start begins an import. The file content is read before Start returns.
func (j *Jobs) Start(userID, source string, opts map[string]string, file io.Reader) (string, error) {
	c, ok := j.Lookup(source)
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
	ids, err := j.partial(ctx, userID)
	if err != nil {
		return res, nil
	}
	j.fill(ctx, ids)
	return res, nil
}

// partial lists the works in libraries that have no full details yet, for one
// user or, with an empty userID, for everyone.
func (j *Jobs) partial(ctx context.Context, userID string) ([]string, error) {
	rows, err := j.Store.DB.QueryContext(ctx, `SELECT DISTINCT m.id FROM metadata m JOIN user_to_entity ue ON ue.entity_id = m.id AND ue.entity_lot = 'metadata'
		WHERE (? = '' OR ue.user_id = ?) AND m.is_partial = 1 AND m.source <> 'custom'`, userID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (j *Jobs) lacks(ctx context.Context, id string) (partial bool) {
	j.Store.DB.QueryRowContext(ctx, `SELECT is_partial FROM metadata WHERE id = ?`, id).Scan(&partial)
	return partial
}

const (
	fillPause    = 700 * time.Millisecond // between two works
	fillAttempts = 5                      // per work, when the provider is busy
	fillWait     = time.Minute            // when a busy provider does not say how long
	fillMaxWait  = 5 * time.Minute
)

// fill fetches full details slowly so providers are not flooded. When a
// provider answers that there were too many requests (or that it is down), the
// same work is tried again after the time it asked for.
func (j *Jobs) fill(ctx context.Context, ids []string) {
	j.filling.Lock()
	defer j.filling.Unlock()
	failed := 0
	for _, id := range ids {
		var err error
		if !j.lacks(ctx, id) { // fetched while this one waited
			continue
		}
		for attempt := 1; ; attempt++ {
			err = j.FillDetails(ctx, id)
			wait, busy := busyFor(err)
			if !busy || attempt == fillAttempts || !j.pause(ctx, wait) {
				break
			}
		}
		if err != nil {
			failed++
			j.Log.Warn("details not fetched", "id", id, "err", err)
		}
		if !j.pause(ctx, fillPause) {
			return
		}
	}
	if len(ids) > 0 {
		j.Log.Info("details fetched", "works", len(ids)-failed, "failed", failed)
	}
}

// busyFor tells whether err means "try again later", and how much later.
func busyFor(err error) (time.Duration, bool) {
	var se *common.StatusError
	if !errors.As(err, &se) || (se.Code != http.StatusTooManyRequests && se.Code < 500) {
		return 0, false
	}
	if se.RetryAfter <= 0 {
		return fillWait, true
	}
	return min(se.RetryAfter+time.Second, fillMaxWait), true
}

// pause waits, and reports false when ctx ended first.
func (j *Jobs) pause(ctx context.Context, d time.Duration) bool {
	if j.sleep != nil {
		j.sleep(d)
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// Resume fetches the details that an earlier import left out, for example
// because the server was restarted. It starts a goroutine only when there are some.
func (j *Jobs) Resume(ctx context.Context) {
	if j.FillDetails == nil {
		return
	}
	ids, err := j.partial(ctx, "")
	if err != nil || len(ids) == 0 {
		return
	}
	go j.fill(ctx, ids)
}

const nudgeWait = 5 * time.Second // more may be recorded, or the page of the work opened

// Nudge fetches the details that works in libraries lack, soon and in the
// background. Without them a work is missing from genres and from the time in
// the statistics.
func (j *Jobs) Nudge() {
	if j.FillDetails == nil || !j.nudged.CompareAndSwap(false, true) {
		return
	}
	go func() {
		ctx := context.Background()
		j.pause(ctx, nudgeWait)
		j.nudged.Store(false)
		if ids, err := j.partial(ctx, ""); err == nil && len(ids) > 0 {
			j.fill(ctx, ids)
		}
	}()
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
