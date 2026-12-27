package main

import (
	"strings"

	"github.com/rurutheGeek/ikki/internal/i18n"
	"github.com/rurutheGeek/ikki/internal/notify"
	"github.com/rurutheGeek/ikki/internal/plugins"
	"github.com/rurutheGeek/ikki/internal/store"
)

// integrationPlugins has one plugin for each application.
var integrationPlugins = []struct{ plugin, integration, kind string }{
	{"kavita", "kavita", "yank"},
	{"navidrome", "navidrome", "yank"},
	{"jellyfin", "jellyfin_sink", "sink"},
	{"emby", "emby_sink", "sink"},
	{"plex", "plex_sink", "sink"},
	{"kodi", "kodi_sink", "sink"},
	{"radarr", "radarr", "push"},
	{"sonarr", "sonarr", "push"},
	{"generic-json", "generic_json_sink", "sink"},
}

// nativePlugins lists the parts of ikki that are turned on and off like plugins. They
// are written in Go and need no process of their own. What people had set up
// before these were plugins was turned on by 0007_plugins.sql.
func nativePlugins() []*plugins.Plugin {
	var out []*plugins.Plugin
	add := func(id, name string, part plugins.ServerPart) {
		out = append(out, &plugins.Plugin{ID: id, Name: inAllLanguages(name), Version: "1", Author: "ruruthegeek", API: plugins.API,
			Native: true, ServerPart: part})
	}
	for _, id := range store.Features {
		add(id, "nav."+id, plugins.ServerPart{})
	}
	for _, x := range integrationPlugins {
		name := "integration." + x.integration
		add(x.plugin, name, plugins.ServerPart{Integrations: []plugins.Link{{ID: x.integration, Name: inAllLanguages(name), Kind: x.kind}}})
	}
	for _, p := range notify.Platforms {
		name := "notify.platform." + p.Lot
		add(strings.ReplaceAll(p.Lot, "_", "-"), name, plugins.ServerPart{Notifications: []plugins.Link{{ID: p.Lot, Name: inAllLanguages(name)}}})
	}
	return out
}

func inAllLanguages(key string) plugins.Text {
	t := plugins.Text{}
	for _, l := range i18n.Languages {
		t[l.Code] = i18n.T(l.Code, key)
	}
	return t
}
