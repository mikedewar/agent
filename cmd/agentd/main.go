// Command agentd is the backend binary with sub-commands for each service:
// api, router, worker, scheduler, admin, mcp-shim and migrate. Only
// mcp-shim is wired up so far (issue #4 / Phase 0 Spike S2); the rest
// land in Phase 1+.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mikedewar/agent/internal/mcpshim"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "mcp-shim":
		if err := runMCPShim(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "agentd mcp-shim:", err)
			os.Exit(1)
		}
	case "-h", "--help", "help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "agentd: unknown subcommand %q\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: agentd <subcommand> [args]")
	fmt.Fprintln(os.Stderr, "subcommands:")
	fmt.Fprintln(os.Stderr, "  mcp-shim --socket <path> --token <exec-token>")
}

func runMCPShim(args []string) error {
	fs := flag.NewFlagSet("mcp-shim", flag.ContinueOnError)
	socket := fs.String("socket", "", "unix socket the parent worker is listening on (required)")
	token := fs.String("token", "", "execution token presented to the parent on hello (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *socket == "" || *token == "" {
		return fmt.Errorf("--socket and --token are required")
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	server := mcpshim.NewServer(mcpshim.Config{
		ParentSocket:   *socket,
		ExecutionToken: *token,
	})
	return server.Run(ctx, &mcp.StdioTransport{})
}
