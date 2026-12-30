package plugins

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/rurutheGeek/ikki/internal/media"
)

// Lot is a kind of works that a plugin adds. No script runs for it: ikki shows
// and stores the works itself, by what is declared here.
type Lot struct {
	ID          media.Lot         `json:"id"`
	Name        Text              `json:"name"`
	Icon        string            `json:"icon"` // one of ikki's icons, or an .svg of the plugin
	States      []media.SeenState `json:"states"`
	Parts       []string          `json:"parts"`
	Fields      []LotField        `json:"fields"`       // of a work
	EntryFields []LotField        `json:"entry_fields"` // of an entry of the history
	Card        string            `json:"card"`         // the field shown on cards
	Genres      []Text            `json:"genres"`
	Words       map[string]Text   `json:"words"`

	SVG string `json:"-"`
}

type LotField struct {
	Name   string `json:"name"`
	Label  Text   `json:"label"`
	Type   string `json:"type"`   // text | number | url | date | rows
	Unit   Text   `json:"unit"`   // of a number, written after it
	Link   string `json:"link"`   // a web address with {value} and {title}
	Shared bool   `json:"shared"` // of an entry: others see it with the review

	Columns []LotField `json:"columns"` // of the type rows: what each row has
}

// Words are what a kind can call differently, with the text of ikki each one
// takes the place of.
var Words = map[string]string{
	"in_progress": "state.in_progress", "completed": "state.completed", "on_a_hold": "state.on_a_hold", "dropped": "state.dropped", "unseen": "state.unseen",
	"watchlist": "collection.system.watchlist", "owned": "collection.system.owned",
	"title": "custom.title", "creators": "custom.creators", "release_date": "custom.publish_date",
	"add_entry": "action.mark_seen", "started_on": "progress.started_on", "finished_on": "progress.finished_on",
	"watched_on": "progress.watched_on", "time_spent": "time_label.other",
	"by_title": "sort.title", "by_time_spent": "sort.time_spent.other", "by_times": "sort.times_seen", "by_release_date": "sort.release_date",
}

var (
	lotPattern   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)
	fieldPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
)

func (p *Plugin) checkLots(fsys fs.FS) error {
	seen := map[media.Lot]bool{}
	for i := range p.Lots {
		x := &p.Lots[i]
		switch {
		case !lotPattern.MatchString(string(x.ID)) || seen[x.ID]:
			return errors.New("every entry needs an id of its own, of lowercase letters, digits and _")
		case x.ID.Own():
			return fmt.Errorf("ikki has the kind %q itself", x.ID)
		case x.Name.In("en") == "":
			return fmt.Errorf("%s has no name", x.ID)
		}
		seen[x.ID] = true
		var err error
		if x.SVG, err = readIcon(fsys, x.Icon); err != nil {
			return err
		}
		if len(x.States) == 0 {
			x.States = media.AllStates
		}
		for j, st := range x.States {
			if !slices.Contains(media.AllStates, st) || slices.Contains(x.States[:j], st) {
				return fmt.Errorf("%s: states: %q is not one of in_progress, completed, on_a_hold and dropped, or there twice", x.ID, st)
			}
		}
		for _, part := range x.Parts {
			if !slices.Contains(media.KindParts, part) {
				return fmt.Errorf("%s: parts: %q is not one of %s", x.ID, part, strings.Join(media.KindParts, ", "))
			}
		}
		if err := checkLotFields("fields", x.Fields); err != nil {
			return fmt.Errorf("%s: %w", x.ID, err)
		}
		if err := checkLotFields("entry_fields", x.EntryFields); err != nil {
			return fmt.Errorf("%s: %w", x.ID, err)
		}
		if x.Card != "" && !slices.ContainsFunc(x.Fields, func(f LotField) bool { return f.Name == x.Card }) {
			return fmt.Errorf("%s: card: there is no field %q", x.ID, x.Card)
		}
		for _, g := range x.Genres {
			if g.In("en") == "" {
				return fmt.Errorf("%s: genres: an entry has no text", x.ID)
			}
		}
		for w, text := range x.Words {
			if Words[w] == "" {
				return fmt.Errorf("%s: words: %q is not one of %s", x.ID, w, strings.Join(slices.Sorted(maps.Keys(Words)), ", "))
			}
			if text.In("en") == "" {
				return fmt.Errorf("%s: words: %s has no text", x.ID, w)
			}
		}
	}
	return nil
}

func checkLotFields(where string, list []LotField) error {
	seen := map[string]bool{}
	for i := range list {
		f := &list[i]
		if f.Type == "" {
			f.Type = "text"
		}
		switch {
		case !fieldPattern.MatchString(f.Name) || seen[f.Name]:
			return fmt.Errorf("%s: every field needs a name of its own, of lowercase letters, digits and _", where)
		case f.Label.In("en") == "":
			return fmt.Errorf("%s: %s has no label", where, f.Name)
		case !slices.Contains([]string{"text", "number", "url", "date", media.TypeRows}, f.Type):
			return fmt.Errorf("%s: the type of %s must be one of text, number, url, date, rows", where, f.Name)
		case (f.Type == media.TypeRows) != (len(f.Columns) > 0):
			return fmt.Errorf("%s: %s: the type rows needs columns, and only that type has them", where, f.Name)
		case f.Type == media.TypeRows && (where != "entry_fields" || f.Link != ""):
			return fmt.Errorf("%s: %s: the type rows is for entry_fields, without a link", where, f.Name)
		case len(f.Unit) > 0 && f.Type != "number":
			return fmt.Errorf("%s: %s: a unit is for a number", where, f.Name)
		case f.Link != "" && (!strings.HasPrefix(f.Link, "https://") || f.Type == "url"):
			return fmt.Errorf("%s: %s: link must be an https address, and not on a url", where, f.Name)
		case f.Shared && where != "entry_fields":
			return fmt.Errorf("%s: %s: shared is for entry_fields; those of a work are seen by everyone", where, f.Name)
		}
		if err := checkLotFields("columns", f.Columns); err != nil {
			return fmt.Errorf("%s: %s: %w", where, f.Name, err)
		}
		seen[f.Name] = true
	}
	return nil
}
