package web

import (
	"html/template"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/rurutheGeek/ikki/internal/i18n"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

// How the pages show the kinds of works, ikki's own and those of plugins.

// lotName stays readable when the plugin of a kind is gone.
func lotName(lang string, l media.Lot) string { return i18n.Name(lang, "lot.", string(l)) }

func lotIcon(l media.Lot) template.HTML {
	if name := ownIcons[l]; name != "" {
		return icon(name)
	}
	if k := media.KindOf(l); k != nil {
		if k.SVG != "" {
			return template.HTML(k.SVG) // as trusted as the plugin's script
		}
		if v := icon(k.Icon); v != "" {
			return v
		}
	}
	return icon("puzzle")
}

var ownIcons = map[media.Lot]string{
	media.Anime: "device-tv", media.Manga: "book-2", media.VideoGame: "device-gamepad-2", media.Movie: "movie",
	media.Show: "device-tv", media.Book: "book", media.AudioBook: "headphones", media.Podcast: "microphone",
	media.Music: "music", media.ComicBook: "books", media.VisualNovel: "books",
}

// lotOf is the kind of a work that may not be there.
func lotOf(m *store.Metadata) media.Lot {
	if m == nil {
		return ""
	}
	return m.Lot
}

func word(lang string, l media.Lot, key string) string { return i18n.Word(lang, string(l), key) }

// stateName is a state in the words of a kind; "" is any kind.
func stateName(lang string, l media.Lot, state any) string {
	var s string
	switch x := state.(type) {
	case string:
		s = x
	case media.SeenState:
		s = string(x)
	}
	return word(lang, l, "state."+s)
}

// formStates are the states a form offers, a finished entry first.
func formStates(l media.Lot) []media.SeenState {
	out := slices.Clone(l.States())
	slices.SortStableFunc(out, func(a, b media.SeenState) int {
		return btoi(b == media.Completed) - btoi(a == media.Completed)
	})
	return out
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// filterStates are the choices of the list of a kind.
func filterStates(l media.Lot) []string {
	if l.Own() {
		return []string{"in_progress", "on_a_hold", "completed", "dropped", "unseen"}
	}
	var out []string
	for _, st := range l.States() {
		out = append(out, string(st))
	}
	return append(out, "unseen")
}

// listFits reports whether a list makes sense for a kind.
func listFits(l media.Lot, system string) bool {
	return system != "owned" || l.Has(media.PartOwned)
}

// listName is the name of a collection in the words of a kind, if there is one.
func listName(lang string, kind any, system, name string) string {
	if system == "" {
		return name
	}
	l, _ := kind.(media.Lot)
	return word(lang, l, "collection.system."+system)
}

func timeLabel(lang string, l media.Lot) string {
	if l.Own() {
		return i18n.T(lang, "time_label."+string(l))
	}
	return word(lang, l, "time_label.other")
}

// sortNames are the orders of the list of a kind with their names.
func sortNames(lang string, l media.Lot) [][2]string {
	var out [][2]string
	for _, by := range []string{"last_updated", "title", "release_date", "rating", "times_seen", "last_seen", "time_spent"} {
		switch {
		case by == "release_date" && !l.Has(media.PartReleaseDate), by == "time_spent" && !l.Has(media.PartTime):
		case by == "time_spent" && l.Own():
			out = append(out, [2]string{by, i18n.T(lang, "sort.time_spent."+string(l))})
		case by == "time_spent":
			out = append(out, [2]string{by, word(lang, l, "sort.time_spent.other")})
		default:
			out = append(out, [2]string{by, word(lang, l, "sort."+by)})
		}
	}
	return out
}

// shownField is a field with its value, as text.
type shownField struct {
	Label, Text, Href string
	Rows              []string
	Total             string // of more than one row
}

func number(lang, unit, v string) string {
	whole, rest, _ := strings.Cut(v, ".")
	sign := ""
	if strings.HasPrefix(whole, "-") {
		sign, whole = "-", whole[1:]
	}
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	if rest != "" {
		whole += "." + rest
	}
	if unit != "" {
		whole += i18n.T(lang, unit)
	}
	return sign + whole
}

func fieldText(lang string, f *media.KindField, v string) string {
	if f.Type == "number" && v != "" {
		return number(lang, f.Unit, v)
	}
	return v
}

func shownFields(lang, title string, defs []media.KindField, values media.Fields) []shownField {
	var out []shownField
	for i := range defs {
		f := &defs[i]
		v := values[f.Name]
		if v.IsZero() {
			continue
		}
		x := shownField{Label: i18n.T(lang, f.Label), Text: fieldText(lang, f, v.Text), Href: f.Href(v.Text, title)}
		if f.Type == "url" {
			x.Text = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(v.Text, "https://"), "http://"), "/")
		}
		for _, r := range v.Rows {
			var cells []string
			for j := range f.Columns {
				if c := &f.Columns[j]; r[c.Name] != "" {
					cells = append(cells, fieldText(lang, c, r[c.Name]))
				}
			}
			x.Rows = append(x.Rows, strings.Join(cells, " "))
		}
		if len(v.Rows) > 1 {
			for j := range f.Columns {
				if c := &f.Columns[j]; c.Type == "number" {
					if sum := v.Total(c.Name); sum != 0 {
						x.Total = number(lang, c.Unit, trimNumber(sum))
					}
					break
				}
			}
		}
		out = append(out, x)
	}
	return out
}

func trimNumber(n float64) string {
	s := strconv.FormatFloat(n, 'f', 2, 64)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}

// workFields are the fields of a work of a kind that a plugin adds.
func workFields(lang string, m *store.Metadata) []shownField {
	if k := media.KindOf(m.Lot); k != nil {
		return shownFields(lang, m.Title, k.Fields, m.Specifics.Fields)
	}
	return nil
}

func entryFields(lang string, l media.Lot, e store.SeenExtra) []shownField {
	if k := media.KindOf(l); k != nil {
		return shownFields(lang, "", k.EntryFields, e.Fields)
	}
	return nil
}

// cardField is what a card shows beside the kind, such as where a place is.
func cardField(lang string, m *store.Metadata) string {
	k := media.KindOf(m.Lot)
	if k == nil {
		return ""
	}
	f := k.Field(k.Card, false)
	if f == nil {
		return ""
	}
	return fieldText(lang, f, m.Specifics.Fields[f.Name].Text)
}

// formField is a field to fill in.
type formField struct {
	Name, Label, Type, Unit, Value string
	Columns                        []formField
	Rows                           [][]formField // at least one
	Sum                            bool          // there is a number to add up
}

func formFieldOf(lang, name string, f *media.KindField, v string) formField {
	x := formField{Name: name, Label: i18n.T(lang, f.Label), Type: f.Type, Value: v}
	if f.Unit != "" {
		x.Unit = strings.TrimSpace(i18n.T(lang, f.Unit))
	}
	return x
}

// fieldInputs are the fields of a form about a work or an entry of a kind.
func fieldInputs(lang string, l media.Lot, entry bool, values media.Fields) []formField {
	k := media.KindOf(l)
	if k == nil {
		return nil
	}
	defs := k.Fields
	if entry {
		defs = k.EntryFields
	}
	var out []formField
	for i := range defs {
		f := &defs[i]
		x := formFieldOf(lang, fieldPrefix+f.Name, f, values[f.Name].Text)
		if f.Type == media.TypeRows {
			row := func(r map[string]string) (out []formField) {
				for j := range f.Columns {
					c := &f.Columns[j]
					out = append(out, formFieldOf(lang, x.Name+"."+c.Name, c, r[c.Name]))
				}
				return out
			}
			x.Columns = row(nil)
			for _, r := range values[f.Name].Rows {
				x.Rows = append(x.Rows, row(r))
			}
			if len(x.Rows) == 0 {
				x.Rows = append(x.Rows, x.Columns)
			}
			x.Sum = slices.ContainsFunc(f.Columns, func(c media.KindField) bool { return c.Type == "number" })
		}
		out = append(out, x)
	}
	return out
}

const fieldPrefix = "field_"

// fieldsFromForm reads what fieldInputs made. A field that was not sent keeps
// its value of old.
func fieldsFromForm(form url.Values, l media.Lot, entry bool, old media.Fields) media.Fields {
	k := media.KindOf(l)
	if k == nil {
		return old
	}
	defs := k.Fields
	if entry {
		defs = k.EntryFields
	}
	out := media.Fields{}
	for _, f := range defs {
		name := fieldPrefix + f.Name
		if !form.Has(name) {
			if v, ok := old[f.Name]; ok {
				out[f.Name] = v
			}
			continue
		}
		if f.Type != media.TypeRows {
			out[f.Name] = media.Value{Text: form.Get(name)}
			continue
		}
		var rows []map[string]string
		for _, c := range f.Columns {
			for i, v := range form[name+"."+c.Name] {
				if i == len(rows) {
					rows = append(rows, map[string]string{})
				}
				rows[i][c.Name] = v
			}
		}
		out[f.Name] = media.Value{Rows: rows}
	}
	return media.CleanFields(l, entry, out)
}
