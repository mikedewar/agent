// Command agent is the Rex-host client with sub-commands for each pane:
// chat, sessions, timeline, ontology, inspect and workspace. Subcommands
// land in Phase 5 and Phase 9; this stub exists so `go build ./...` passes
// on a fresh checkout (issue #1).
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "agent: not implemented yet (see plan/phase-05-client-api-and-rex-slice.md)")
	os.Exit(2)
}
