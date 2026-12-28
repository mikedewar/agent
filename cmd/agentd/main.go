// Command agentd is the backend binary with sub-commands for each service:
// api, router, worker, scheduler, admin, mcp-shim and migrate. Subcommands
// land in later phases; this stub exists so `go build ./...` passes on a
// fresh checkout (issue #1).
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "agentd: not implemented yet (see plan/phase-01-single-session-runtime.md)")
	os.Exit(2)
}
