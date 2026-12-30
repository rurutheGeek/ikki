package media

import (
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Kind is a kind of works that a plugin adds. Its texts are in i18n, under
// "lot.<id>", "word.<id>.<key>" and the Label and Unit of each field.
type Kind struct {
	Lot         Lot
	Plugin      string
	Icon        string      // the name of one of ikki's icons
	SVG         string      // or the icon itself
	States      []SeenState // the ones a user chooses from, the usual one first
	Parts       []string    // what works and entries of ikki's own kinds have and this one has too
	Fields      []KindField // of a work
	EntryFields []KindField // of one entry of the history
	Card        string      // the field shown on cards
	HasGenres   bool        // it names genres
}

// KindField is something a work or an entry of a kind has.
type KindField struct {
	Name   string
	Type   string // text | number | url | date | rows
	Label  string // i18n key
	Unit   string // i18n key, or ""
	Link   string // a web address with {value} and {title}
	Shared bool   // of an entry: shown to others with the review

	Columns []KindField // of the type rows
}

const TypeRows = "rows"

// The parts a kind can have.
const (
	PartReleaseDate = "release_date"
	PartCreators    = "creators"
	PartStartDate   = "start_date"
	PartProgress    = "progress"
	PartTime        = "time_spent"
	PartWatchedOn   = "watched_on"
	PartOwned       = "owned"
)

var KindParts = []string{PartReleaseDate, PartCreators, PartStartDate, PartProgress, PartTime, PartWatchedOn, PartOwned}

// AllStates are the states of ikki's own kinds.
var AllStates = []SeenState{InProgress, Completed, OnAHold, Dropped}

var kinds atomic.Pointer[[]Kind]

// SetKinds replaces the kinds that plugins add.
func SetKinds(list []Kind) { kinds.Store(&list) }

func addedKinds() []Kind {
	if p := kinds.Load(); p != nil {
		return *p
	}
	return nil
}

// KindOf returns the kind a plugin adds under this name, or nil.
func KindOf(l Lot) *Kind {
	list := addedKinds()
	for i := range list {
		if list[i].Lot == l {
			return &list[i]
		}
	}
	return nil
}

// AllLots are ikki's own kinds and then those of plugins.
func AllLots() []Lot {
	out := slices.Clone(Lots)
	for _, k := range addedKinds() {
		out = append(out, k.Lot)
	}
	return out
}

// Own reports whether a kind is one of ikki's.
func (l Lot) Own() bool { return slices.Contains(Lots, l) }

// Has reports whether a kind has a part. Works stay when the plugin of their
// kind is gone; those have none.
func (l Lot) Has(part string) bool {
	if l.Own() {
		return true
	}
	k := KindOf(l)
	return k != nil && slices.Contains(k.Parts, part)
}

// States are the states a user chooses from.
func (l Lot) States() []SeenState {
	if k := KindOf(l); k != nil {
		return k.States
	}
	return AllStates
}

// Field returns the field of a work or, with entry, of an entry.
func (k *Kind) Field(name string, entry bool) *KindField {
	if k == nil {
		return nil
	}
	list := k.Fields
	if entry {
		list = k.EntryFields
	}
	for i := range list {
		if list[i].Name == name {
			return &list[i]
		}
	}
	return nil
}

// Href is where the value of a field leads to, or "".
func (f *KindField) Href(value, title string) string {
	switch {
	case value == "":
		return ""
	case f.Type == "url":
		return value
	case f.Link != "":
		esc := func(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") } // for a path as well
		return strings.NewReplacer("{value}", esc(value), "{title}", esc(title)).Replace(f.Link)
	}
	return ""
}

const maxFieldLen = 2000

var dayPattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// clean returns a value as it is stored, "" when it does not fit the type.
func (f *KindField) clean(v string) string {
	v = strings.TrimSpace(v)
	if r := []rune(v); len(r) > maxFieldLen {
		v = string(r[:maxFieldLen])
	}
	switch f.Type {
	case "number":
		v = strings.Map(func(r rune) rune {
			switch {
			case r >= '０' && r <= '９':
				return r - '０' + '0'
			case r == '．':
				return '.'
			case r == ',' || r == '，' || r == ' ':
				return -1
			}
			return r
		}, v)
		n, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || math.Abs(n) > 1e15 {
			return ""
		}
		return strconv.FormatFloat(n, 'f', -1, 64)
	case "url":
		u, err := url.Parse(v)
		if err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
			return ""
		}
	case "date":
		if _, err := time.Parse("2006-01-02", v); err != nil || !dayPattern.MatchString(v) {
			return ""
		}
	}
	return v
}

// maxRows is how many rows a field holds.
const maxRows = 100

// CleanFields keeps the values that a kind has a field for, as they are
// stored. When the plugin is gone nobody knows, and all stay.
func CleanFields(l Lot, entry bool, in Fields) Fields {
	if len(in) == 0 || l.Own() {
		return nil
	}
	k := KindOf(l)
	if k == nil {
		return in
	}
	out := Fields{}
	for name, v := range in {
		f := k.Field(name, entry)
		if f == nil {
			continue
		}
		var kept Value
		if f.Type != TypeRows {
			kept.Text = f.clean(v.Text)
		} else {
			for _, r := range v.Rows {
				row := map[string]string{}
				for i := range f.Columns {
					c := &f.Columns[i]
					if x := c.clean(r[c.Name]); x != "" {
						row[c.Name] = x
					}
				}
				if len(row) > 0 && len(kept.Rows) < maxRows {
					kept.Rows = append(kept.Rows, row)
				}
			}
		}
		if !kept.IsZero() {
			out[name] = kept
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Total adds up a column.
func (v Value) Total(column string) float64 {
	sum := 0.0
	for _, r := range v.Rows {
		n, _ := strconv.ParseFloat(r[column], 64)
		sum += n
	}
	return sum
}
