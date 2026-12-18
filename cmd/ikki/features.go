package main

import (
	"context"

	"github.com/rurutheGeek/ikki/internal/integrations"
	"github.com/rurutheGeek/ikki/internal/notify"
	"github.com/rurutheGeek/ikki/internal/transfer"
	"github.com/rurutheGeek/ikki/internal/web"
)

// wireFeatures attaches optional features. Each one starts background work
// only when it is used or configured, so unused features cost no memory.
func wireFeatures(ctx context.Context, srv *web.Server) {
	srv.Imports = &transfer.Jobs{Store: srv.Store, Log: srv.Log, FillDetails: srv.FillDetails}
	srv.Imports.Register(transfer.GenericJSON{})
	srv.Imports.Register(allImporters(srv.Cfg.Providers)...)

	srv.Notifier = &notify.Service{Store: srv.Store, Log: srv.Log, BaseURL: srv.Cfg.BaseURL, Refresh: srv.RefreshForMonitor}
	srv.Notify = srv.Notifier.Event
	srv.Notifier.EnsureMonitor() // no-op unless someone set up notifications

	srv.Integrations = &integrations.Service{Store: srv.Store, Log: srv.Log, EnsureDetails: srv.FillDetails}
	srv.Integrations.Register(allIntegrations(srv.Registry)...)
	srv.Integrations.FindShow = showFinder(srv.Registry)
	srv.Integrations.EnsureYank() // no-op unless a fetching integration exists
}
