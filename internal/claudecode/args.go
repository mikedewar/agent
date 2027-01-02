package claudecode

import (
	"errors"
	"sort"
	"strings"
)

// ErrUnsupportedCLIVersion is returned when BuildArgs is called with a
// CLI version that this adapter has not been pinned to. Pinning is
// test-first: see VERSIONS.md and Spike S1.
var ErrUnsupportedCLIVersion = errors.New("claudecode: unsupported CLI version")

// SupportedCLIVersions lists the CLI versions this adapter knows how to
// invoke. The first and only entry is the phase-0 baseline.
var SupportedCLIVersions = []string{"2.1.220"}

// TurnOptions captures the knobs a caller sets per turn. The adapter turns
// these into CLI flags via BuildArgs.
type TurnOptions struct {
	// MCPConfigPath is the path to the generated mcp-config JSON file.
	// Empty ⇒ no --mcp-config / --strict-mcp-config flags.
	MCPConfigPath string

	// AllowedTools is passed verbatim to --allowedTools, space-joined.
	// Typically {"mcp__harness__*"}. Ignored when empty.
	AllowedTools []string

	// DisallowedNative is space-joined into --disallowedTools. Defaults to
	// DefaultDisallowedNative() at the call site; pass that explicitly.
	DisallowedNative []string

	// SystemPromptAppend, when non-empty, becomes --append-system-prompt.
	SystemPromptAppend string

	// JSONSchema, when non-empty, becomes --json-schema (structured output
	// mode). The string is the schema JSON.
	JSONSchema string

	// NoSessionPersistent adds --no-session-persistence. Effectively
	// always true in production; default is also true.
	NoSessionPersistent bool

	// ToolsEmpty passes `--tools ""` to explicitly disable every built-in
	// tool. Used by the router's startup self-test and any turn that
	// doesn't bring its own MCP config.
	ToolsEmpty bool
}

// DefaultDisallowedNative returns the complete list of native file/shell
// tool names the adapter refuses to expose to Claude.
func DefaultDisallowedNative() []string {
	return []string{
		"Bash", "Edit", "Read", "Write", "Glob", "Grep",
		"NotebookEdit", "WebFetch", "WebSearch",
		"TodoWrite", "Task", "Agent",
	}
}

// BuildArgs returns the argv (without the leading "claude") for one turn.
// The order matches VERSIONS.md for 2.1.220.
func BuildArgs(cliVersion string, opts TurnOptions) ([]string, error) {
	if !isSupportedVersion(cliVersion) {
		return nil, ErrUnsupportedCLIVersion
	}

	args := []string{"-p"}

	if opts.NoSessionPersistent {
		args = append(args, "--no-session-persistence")
	}

	args = append(args, "--output-format", "stream-json", "--verbose")

	if opts.MCPConfigPath != "" {
		args = append(args, "--mcp-config", opts.MCPConfigPath, "--strict-mcp-config")
	}

	if len(opts.AllowedTools) > 0 {
		args = append(args, "--allowedTools", strings.Join(opts.AllowedTools, " "))
	}

	if len(opts.DisallowedNative) > 0 {
		banned := append([]string(nil), opts.DisallowedNative...)
		sort.Strings(banned)
		args = append(args, "--disallowedTools", strings.Join(banned, " "))
	}

	if opts.ToolsEmpty {
		args = append(args, "--tools", "")
	}

	if opts.SystemPromptAppend != "" {
		args = append(args, "--append-system-prompt", opts.SystemPromptAppend)
	}

	if opts.JSONSchema != "" {
		args = append(args, "--json-schema", opts.JSONSchema)
	}

	return args, nil
}

func isSupportedVersion(v string) bool {
	for _, supported := range SupportedCLIVersions {
		if supported == v {
			return true
		}
	}
	return false
}
