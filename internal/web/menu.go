package web

import (
	"slices"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

type menuItem struct{ Key, Href, Icon string }

// The entries of the side menu that are not a kind of media, by group. A user
// can hide any of them; settings and logout are always there.
var menuGroups = map[string][]menuItem{
	"top": {{"dashboard", "/", "home"}, {"activity", "/activity", "message"}},
	"library": {{"collections", "/collections", "stack-2"}, {"following", "/following", "user"}, {"genres", "/genres", "category"},
		{"calendar", "/calendar", "calendar"}, {"statistics", "/statistics", "chart-bar"}, {"compare", "/compare", "arrows-diff"}},
}

// menuItems are the entries of a group that the user has not turned off as a plugin.
func menuItems(u *store.User, group string) []menuItem {
	return slices.DeleteFunc(slices.Clone(menuGroups[group]), func(it menuItem) bool {
		return u != nil && slices.Contains(store.Features, it.Key) && !u.Preferences.PluginOn(it.Key)
	})
}

func shownMenu(u *store.User, group string) []menuItem {
	var out []menuItem
	for _, it := range menuItems(u, group) {
		if u == nil || u.Preferences.MenuShown(it.Key) {
			out = append(out, it)
		}
	}
	return out
}

func shownLots(u *store.User) []media.Lot {
	var out []media.Lot
	for _, l := range media.AllLots() {
		if u == nil || u.Preferences.LotEnabled(l) {
			out = append(out, l)
		}
	}
	return out
}

// hiddenMenu lists the entries that are not among shown.
func hiddenMenu(shown []string) []string {
	on := map[string]bool{}
	for _, k := range shown {
		on[k] = true
	}
	var out []string
	for _, g := range []string{"top", "library"} {
		for _, it := range menuGroups[g] {
			if !on[it.Key] {
				out = append(out, it.Key)
			}
		}
	}
	return out
}
