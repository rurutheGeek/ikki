// Package plugins holds the plugins that come with ikki. They use nothing that
// other plugins cannot use; docs/plugins.md describes the format.
package plugins

import "embed"

//go:embed */*
var FS embed.FS
