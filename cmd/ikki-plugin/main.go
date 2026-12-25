// Command ikki-plugin runs the server.js of a plugin. ikki starts it when the
// plugin is used and ends it a while later. It is not for people to start.
package main

import (
	"os"

	"github.com/rurutheGeek/ikki/internal/plugins/jsrun"
)

func main() { os.Exit(jsrun.Main(os.Stdin, os.Stdout)) }
