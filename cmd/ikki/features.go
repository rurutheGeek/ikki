package main

import (
	"context"
	"path/filepath"
	"time"

	"github.com/rurutheGeek/ikki/internal/config"
	"github.com/rurutheGeek/ikki/internal/integrations"
	"github.com/rurutheGeek/ikki/internal/notify"
	"github.com/rurutheGeek/ikki/internal/plugins"
	"github.com/rurutheGeek/ikki/internal/store"
	"github.com/rurutheGeek/ikki/internal/transfer"
	"github.com/rurutheGeek/ikki/internal/translate"
	"github.com/rurutheGeek/ikki/internal/web"
)

// wireFeatures attaches optional features. Each one starts background work
// only when it is used or configured, so unused features cost no memory.
func wireFeatures(ctx context.Context, srv *web.Server) {
	srv.Imports = &transfer.Jobs{Store: srv.Store, Log: srv.Log, FillDetails: srv.FillDetails, Released: srv.RefreshReleased, NewWorks: srv.CheckPerson}
	// importers that need a key follow the keys set on the admin page
	srv.KeysChanged = func(p config.Providers) {
		srv.Imports.Replace(append(allImporters(p), transfer.GenericJSON{})...)
	}
	srv.LoadKeys(ctx)
	srv.Imports.Resume(ctx) // ends at once when no work lacks details
	srv.Store.Incomplete = srv.Imports.Nudge
	srv.Imports.Keep(ctx)

	srv.Notifier = &notify.Service{Store: srv.Store, Log: srv.Log, BaseURL: srv.Cfg.BaseURL, Refresh: srv.RefreshForMonitor}
	srv.Notify = srv.Notifier.Event
	srv.Notifier.EnsureMonitor() // no-op unless someone set up notifications

	srv.Integrations = &integrations.Service{Store: srv.Store, Log: srv.Log, EnsureDetails: func(ctx context.Context, id string) { srv.FillDetails(ctx, id) }}
	srv.Integrations.Register(allIntegrations(srv.Registry)...)
	srv.Integrations.FindShow = showFinder(srv.Registry)
	srv.Integrations.FindGames = gameFinder(srv.Registry)

	// Only names and files are read here. A plugin's server.js starts when it is used.
	srv.Plugins = &plugins.Set{Native: nativePlugins(), Dir: filepath.Join(srv.Cfg.DataDir, "plugins"), Log: srv.Log, Data: srv.Store, List: srv.Cfg.PluginList,
		Runner: plugins.Runner{Version: srv.Version, Lang: srv.Cfg.DefaultLang}}
	srv.Plugins.Load()
	srv.Store.Records = func() (out []store.RecordKind) {
		for _, r := range srv.Plugins.Records() {
			out = append(out, store.RecordKind{Plugin: r.Plugin, Name: r.Name, Key: r.Key})
		}
		return out
	}
	srv.ApplyPlugins()
	srv.Integrations.EnsureYank() // no-op unless a fetching integration exists

	// Translation does nothing until an administrator turns it on.
	srv.Translator = &translate.Service{DataDir: srv.Cfg.DataDir, Store: translationStore{srv}, Log: srv.Log}
	srv.Translator.Start(ctx, time.Hour)
}

// translationStore lets IKKI_TRANSLATION override the admin switch.
type translationStore struct{ srv *web.Server }

func (t translationStore) TranslationEnabled(ctx context.Context) (bool, error) {
	return t.srv.TranslationEnabled(ctx)
}

func (t translationStore) PendingTranslations(ctx context.Context, lang string, limit int) ([]translate.Pending, int, error) {
	return t.srv.Store.PendingTranslations(ctx, lang, limit)
}

func (t translationStore) SaveTranslation(ctx context.Context, id, lang, source, text string) error {
	return t.srv.Store.SaveTranslation(ctx, id, lang, source, text)
}
