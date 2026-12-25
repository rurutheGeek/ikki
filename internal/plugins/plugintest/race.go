//go:build race

package plugintest

import "time"

// The race detector makes a script many times slower.
const maxTurn = 8 * time.Second
