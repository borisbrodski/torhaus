// torhaus-demo: proof of concept for holding agent messages on the reading side.
//
// Subcommands:
//
//	setup  create accounts and the demo room on a fresh homeserver
//	proxy  the Matrix proxy: agents and humans reach the homeserver only through it
//	bot    a simple scripted agent
//
// Standard library only, on purpose (see Design/Gateway in the vault).
package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: torhaus-demo setup|proxy|bot [flags]")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "setup":
		err = runSetup(os.Args[2:])
	case "proxy":
		err = runProxy(os.Args[2:])
	case "bot":
		err = runBot(os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
