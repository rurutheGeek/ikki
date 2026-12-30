// Package bridge makes what plugins add on the server look like ikki's own
// sources, integrations, importers and notification platforms.
package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/i18n"
	"github.com/rurutheGeek/ikki/internal/integrations"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/notify"
	"github.com/rurutheGeek/ikki/internal/plugins"
	"github.com/rurutheGeek/ikki/internal/plugins/wire"
	"github.com/rurutheGeek/ikki/internal/providers/common"
	"github.com/rurutheGeek/ikki/internal/transfer"
)

// Parts is everything the allowed plugins add.
type Parts struct {
	Kinds        []media.Kind // those of every plugin that is there: no script runs for them
	Sources      []media.Provider
	Integrations []any
	Importers    []transfer.Converter
	Platforms    []notify.Added
	Texts        map[string]map[string]string // for i18n
	// Clashes are, by plugin, names that ikki or another plugin has already.
	Clashes map[string][]string
}

// Own tells which names ikki uses itself.
type Own struct{ Source, Integration, Importer, Platform func(string) bool }

// Collect reads what the allowed plugins of a set add.
func Collect(set *plugins.Set, own Own) Parts {
	out := Parts{Texts: map[string]map[string]string{}, Clashes: map[string][]string{}}
	taken := map[string]bool{}
	for _, p := range set.All() {
		for _, d := range p.Lots {
			if taken["lot."+string(d.ID)] {
				out.Clashes[p.ID] = append(out.Clashes[p.ID], string(d.ID))
				continue
			}
			taken["lot."+string(d.ID)] = true
			out.Kinds = append(out.Kinds, kind(p.ID, d, out.Texts))
		}
		if p.Native || !set.State(p.ID).Allows(p) {
			continue
		}
		free := func(prefix, id string, name plugins.Text, own func(string) bool) bool {
			if own(id) || taken[prefix+id] {
				out.Clashes[p.ID] = append(out.Clashes[p.ID], id)
				return false
			}
			taken[prefix+id] = true
			out.Texts[prefix+id] = name
			return true
		}
		label := func(kind, id string, f plugins.Field) string {
			key := strings.Join([]string{"plugin", p.ID, kind, id, f.Name}, ".")
			out.Texts[key] = f.Label
			return key
		}
		for _, d := range p.Sources {
			if free("source.", d.ID, d.Name, own.Source) {
				out.Sources = append(out.Sources, &source{set, p.ID, d})
			}
		}
		for _, d := range p.Integrations {
			if !free("integration.", d.ID, d.Name, own.Integration) {
				continue
			}
			l := link{set: set, plugin: p.ID, def: d}
			var fields []integrations.Field
			for _, f := range d.Fields {
				fields = append(fields, integrations.Field{Name: f.Name, Label: label("integration", d.ID, f), Type: f.Type, Required: f.Required})
			}
			base := integration{l, fields}
			switch d.Kind {
			case "sink":
				out.Integrations = append(out.Integrations, &sink{base})
			case "yank":
				if y := (yank{base}); d.Login != "" {
					out.Integrations = append(out.Integrations, &loginYank{y})
				} else {
					out.Integrations = append(out.Integrations, &y)
				}
			case "push":
				out.Integrations = append(out.Integrations, &push{base})
			}
		}
		for _, d := range p.Importers {
			if !free("import.source.", d.ID, d.Name, own.Importer) {
				continue
			}
			var fields []transfer.Field
			for _, f := range d.Fields {
				fields = append(fields, transfer.Field{Name: f.Name, Label: label("importer", d.ID, f), Type: f.Type, Required: f.Required})
			}
			out.Importers = append(out.Importers, &importer{link{set: set, plugin: p.ID, def: d}, fields})
		}
		for _, d := range p.Notifications {
			if !free("notify.platform.", d.ID, d.Name, own.Platform) {
				continue
			}
			l := link{set: set, plugin: p.ID, def: d}
			a := notify.Added{Lot: d.ID, Send: l.notify}
			for _, f := range d.Fields {
				a.Fields = append(a.Fields, notify.Field{Name: f.Name, Label: label("notification", d.ID, f), Type: f.Type, Required: f.Required})
			}
			out.Platforms = append(out.Platforms, a)
		}
	}
	return out
}

// kind is a kind of works as ikki sees it. Its texts go to texts.
func kind(plugin string, d plugins.Lot, texts map[string]map[string]string) media.Kind {
	id := string(d.ID)
	k := media.Kind{Lot: d.ID, Plugin: plugin, Icon: d.Icon, SVG: d.SVG, States: d.States, Parts: d.Parts, Card: d.Card, HasGenres: len(d.Genres) > 0}
	texts["lot."+id] = d.Name
	for w, text := range d.Words {
		texts[i18n.WordKey(id, plugins.Words[w])] = text
	}
	for _, g := range d.Genres {
		texts[i18n.GenreKey(g.In("en"))] = g
	}
	var fields func(where string, list []plugins.LotField) []media.KindField
	fields = func(where string, list []plugins.LotField) (out []media.KindField) {
		for _, f := range list {
			x := media.KindField{Name: f.Name, Type: f.Type, Link: f.Link, Shared: f.Shared, Label: where + "." + f.Name}
			x.Columns = fields(x.Label, f.Columns)
			texts[x.Label] = f.Label
			if len(f.Unit) > 0 {
				x.Unit = x.Label + ".unit"
				texts[x.Unit] = f.Unit
			}
			out = append(out, x)
		}
		return out
	}
	k.Fields, k.EntryFields = fields("field."+id, d.Fields), fields("entry_field."+id, d.EntryFields)
	return k
}

// explain turns an error of a script into one the callers know.
func explain(err error) error {
	var e *wire.Error
	if !errors.As(err, &e) || e.Status == 0 {
		return err
	}
	if e.Status == http.StatusNotFound {
		return media.ErrNotFound
	}
	return &common.StatusError{Code: e.Status, Msg: e.Message, RetryAfter: time.Duration(e.RetryAfter) * time.Second}
}

// ---- sources ----

type source struct {
	set    *plugins.Set
	plugin string
	def    plugins.Source
}

func (s *source) Source() media.Source { return media.Source(s.def.ID) }
func (s *source) Lots() []media.Lot    { return s.def.Lots }

// Site is the address that the page of credits links to.
func (s *source) Site() string { return s.def.Site }

func (s *source) call(ctx context.Context, kind string, args, out any) error {
	return explain(s.set.Call(ctx, s.plugin, plugins.Call{Kind: kind, Name: s.def.ID, Args: args}, out))
}

// items fills in what every entry of a list shares and drops useless ones.
func (s *source) items(lot media.Lot, list []media.SearchItem) []media.SearchItem {
	list = slices.DeleteFunc(list, func(x media.SearchItem) bool { return x.Identifier == "" || x.Title == "" })
	for i := range list {
		x := &list[i]
		if x.Source == "" {
			x.Source = s.Source()
		}
		if _, ok := media.ParseLot(string(x.Lot)); !ok {
			x.Lot = lot
		}
		if !isWeb(x.Image) {
			x.Image = ""
		}
	}
	return list
}

func isWeb(s string) bool { return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") }

func webOnly(list []string) []string {
	return slices.DeleteFunc(list, func(x string) bool { return !isWeb(x) })
}

func (s *source) Search(ctx context.Context, lot media.Lot, query string, page int) (media.SearchResults, error) {
	var out media.SearchResults
	err := s.call(ctx, "search", map[string]any{"lot": lot, "query": query, "page": max(page, 1)}, &out)
	out.Items = s.items(lot, out.Items)
	return out, err
}

func (s *source) Details(ctx context.Context, lot media.Lot, identifier string) (media.Details, error) {
	var d *media.Details
	if err := s.call(ctx, "details", map[string]any{"lot": lot, "identifier": identifier}, &d); err != nil {
		return media.Details{}, err
	}
	if d == nil {
		return media.Details{}, media.ErrNotFound
	}
	if d.Title == "" {
		return media.Details{}, fmt.Errorf("the plugin %s gave no title", s.plugin)
	}
	d.Lot, d.Source, d.Identifier = lot, s.Source(), identifier
	d.Images = webOnly(d.Images)
	if !isWeb(d.SourceURL) {
		d.SourceURL = ""
	}
	d.Suggestions = s.items(lot, d.Suggestions)
	d.People = slices.DeleteFunc(d.People, func(x media.PersonRef) bool { return x.Identifier == "" || x.Name == "" })
	for i := range d.People {
		if d.People[i].Source == "" {
			d.People[i].Source = s.Source()
		}
		if !isWeb(d.People[i].Image) {
			d.People[i].Image = ""
		}
	}
	d.Groups = slices.DeleteFunc(d.Groups, func(x media.GroupRef) bool { return x.Identifier == "" || x.Title == "" })
	for i := range d.Groups {
		if d.Groups[i].Source == "" {
			d.Groups[i].Source = s.Source()
		}
		d.Groups[i].Images = webOnly(d.Groups[i].Images)
	}
	return *d, nil
}

func (s *source) GroupDetails(ctx context.Context, lot media.Lot, identifier string) (media.GroupDetails, error) {
	var d *media.GroupDetails
	if err := s.call(ctx, "group", map[string]any{"lot": lot, "identifier": identifier}, &d); err != nil {
		return media.GroupDetails{}, err
	}
	if d == nil || d.Title == "" {
		return media.GroupDetails{}, media.ErrNotFound
	}
	d.Lot, d.Source, d.Identifier = lot, s.Source(), identifier
	d.Images, d.Items = webOnly(d.Images), s.items(lot, d.Items)
	return *d, nil
}

// TellsNewWorks: a plugin may give the release of works.
func (s *source) TellsNewWorks() bool { return true }

func (s *source) PersonDetails(ctx context.Context, identifier string) (media.PersonDetails, error) {
	var d *media.PersonDetails
	if err := s.call(ctx, "person", map[string]any{"identifier": identifier}, &d); err != nil {
		return media.PersonDetails{}, err
	}
	if d == nil || d.Name == "" {
		return media.PersonDetails{}, media.ErrNotFound
	}
	d.Source, d.Identifier = s.Source(), identifier
	d.Images = webOnly(d.Images)
	for i := range d.Works {
		if one := s.items(s.def.Lots[0], []media.SearchItem{d.Works[i].Item}); len(one) == 1 {
			d.Works[i].Item = one[0]
		}
	}
	d.Works = slices.DeleteFunc(d.Works, func(x media.PersonWork) bool { return x.Item.Identifier == "" || x.Item.Title == "" })
	return *d, nil
}

// ---- integrations, importers, notifications ----

type link struct {
	set    *plugins.Set
	plugin string
	def    plugins.Link
}

// call passes the fields somebody filled in. Those of the type url say where
// the script may connect to.
func (l *link) call(ctx context.Context, kind string, fields map[string]string, args map[string]any, file []byte, out any) error {
	return l.callWith(ctx, plugins.Call{Kind: kind, Name: l.def.ID, File: file}, fields, args, out)
}

func (l *link) callWith(ctx context.Context, c plugins.Call, fields map[string]string, args map[string]any, out any) error {
	own := map[string]string{}
	for _, f := range l.def.Fields {
		if v := fields[f.Name]; v != "" {
			own[f.Name] = v
			if f.Type == "url" {
				c.Addresses = append(c.Addresses, v)
			}
		}
	}
	args["settings"] = own
	c.Args = args
	return explain(l.set.Call(ctx, l.plugin, c, out))
}

type integration struct {
	link
	fields []integrations.Field
}

func (i *integration) Provider() string             { return i.def.ID }
func (i *integration) Fields() []integrations.Field { return i.fields }

type sink struct{ integration }

func (s *sink) Parse(settings map[string]string, r *http.Request, body []byte) ([]integrations.Progress, error) {
	headers, query := map[string]string{}, map[string]string{}
	for k, v := range r.Header {
		if k != "Cookie" { // of someone logged in to ikki
			headers[strings.ToLower(k)] = strings.Join(v, ", ")
		}
	}
	for k, v := range r.URL.Query() {
		query[k] = v[0]
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	var out []integrations.Progress
	err := s.call(ctx, "integration", settings, map[string]any{"headers": headers, "query": query, "body": string(body)}, nil, &out)
	return out, err
}

type yank struct{ integration }

func (y *yank) Every() time.Duration { return time.Duration(y.def.Every) * time.Minute }

func (y *yank) Fetch(ctx context.Context, settings map[string]string) ([]integrations.Progress, error) {
	return y.fetch(ctx, plugins.Call{}, settings, map[string]any{})
}

func (y *yank) fetch(ctx context.Context, c plugins.Call, settings map[string]string, args map[string]any) ([]integrations.Progress, error) {
	args["since"] = nil
	if v := settings["_since"]; v != "" {
		args["since"] = v
	}
	c.Kind, c.Name = "integration", y.def.ID
	var out []integrations.Progress
	err := y.callWith(ctx, c, settings, args, &out)
	return out, err
}

// loginYank is a yank whose user logs in to the service first.
type loginYank struct{ yank }

func (y *loginYank) LoginURL() string { return y.def.Login }

func (y *loginYank) Login(ctx context.Context, settings map[string]string) (json.RawMessage, error) {
	var out json.RawMessage
	if err := y.call(ctx, "login", settings, map[string]any{}, nil, &out); err != nil {
		return nil, err
	}
	if len(out) == 0 || string(out) == "null" {
		return nil, fmt.Errorf("the plugin %s gave no session", y.plugin)
	}
	return out, nil
}

func (y *loginYank) FetchAs(ctx context.Context, settings map[string]string, session json.RawMessage, keep func(json.RawMessage) error) ([]integrations.Progress, error) {
	return y.fetch(ctx, plugins.Call{Keep: keep}, settings, map[string]any{"session": session})
}

type push struct{ integration }

func (p *push) Push(ctx context.Context, settings map[string]string, ev integrations.PushEvent) error {
	return p.call(ctx, "integration", settings, map[string]any{"event": ev}, nil, nil)
}

// MaxImport is the largest file for the importer of a plugin: the script holds
// it several times over.
const MaxImport = 10 << 20

type importer struct {
	link
	fields []transfer.Field
}

func (i *importer) Name() string             { return i.def.ID }
func (i *importer) Fields() []transfer.Field { return i.fields }

func (i *importer) Convert(ctx context.Context, opts map[string]string, file io.Reader) (transfer.CompleteExport, error) {
	var out transfer.CompleteExport
	var data []byte
	if file != nil {
		var err error
		if data, err = io.ReadAll(io.LimitReader(file, MaxImport+1)); err != nil {
			return out, err
		}
		if len(data) > MaxImport {
			return out, fmt.Errorf("the file is larger than %d MB", MaxImport>>20)
		}
	}
	if err := i.call(ctx, "import", opts, map[string]any{}, data, &out); err != nil {
		return out, err
	}
	for _, m := range out.Metadata {
		if m.Source == "" {
			return out, fmt.Errorf("the plugin %s gave no source for %q", i.plugin, m.SourceID)
		}
	}
	return out, nil
}

func (l *link) notify(ctx context.Context, settings map[string]string, title, msg string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return l.call(ctx, "notification", settings, map[string]any{"title": title, "message": msg}, nil, nil)
}
