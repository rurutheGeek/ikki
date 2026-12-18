package main

import (
	"context"

	"github.com/rurutheGeek/ikki/internal/web"
)

// wireFeatures attaches optional features. Each one starts background work
// only when it is configured, so unused features cost no memory.
func wireFeatures(ctx context.Context, srv *web.Server) {}
