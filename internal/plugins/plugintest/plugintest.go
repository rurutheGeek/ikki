// Package plugintest lets a test binary take the place of ikki-plugin, so that
// tests of plugins need nothing built first.
package plugintest

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/plugins/jsrun"
)

const name = "ikki-plugin-test"

// Main runs the tests, or server.js when the binary was started for that.
func Main(m *testing.M) {
	if filepath.Base(os.Args[0]) == name {
		jsrun.MaxTurn = 2 * time.Second
		jsrun.MaxMemory = 60 << 20
		os.Exit(jsrun.Main(os.Stdin, os.Stdout))
	}
	os.Exit(m.Run())
}

// Program is what to give plugins.Runner.
func Program(t testing.TB) string {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), name)
	if err := os.Symlink(exe, link); err != nil {
		t.Skip(err)
	}
	return link
}
