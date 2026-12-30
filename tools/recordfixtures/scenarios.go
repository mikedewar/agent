package recordfixtures

// A Scenario is one named invocation of the real Claude CLI whose
// stream-json is committed under
// `internal/claudecode/testdata/<cli-version>/<Name>.jsonl`.
// Every committed fixture must correspond to exactly one scenario
// here, so the weekly canary (tools/canary) can re-record each one
// from its declared Flags + Prompt.
type Scenario struct {
	// Name is the fixture base-name, without ".jsonl".
	Name string
	// Flags are the argv passed to `claude` (NOT including the binary
	// itself). The pinned invocation contract is documented in
	// internal/claudecode/VERSIONS.md.
	Flags []string
	// Prompt is what the recorder pipes to the CLI's stdin.
	Prompt string
	// NeedsMCP is set when the scenario expects the one-tool echo MCP
	// server to be wired via --mcp-config. The recorder writes the
	// MCP config + script to a tmp dir and substitutes the path.
	NeedsMCP bool
}

// Scenarios is the canonical list of fixture scenarios. Adding a
// scenario here and running `recordfixtures -all` should produce
// a new jsonl under testdata/<cli-version>/.
//
// This list intentionally mirrors the fixtures committed by #3 so
// the first canary run has something to diff against.
func Scenarios() []Scenario {
	common := []string{
		"-p", "--no-session-persistence",
		"--output-format", "stream-json",
		"--verbose",
	}
	withNoTools := append(append([]string{}, common...), "--tools", "")

	return []Scenario{
		{
			Name:   "say-hi",
			Flags:  withNoTools,
			Prompt: "say exactly: hi",
		},
		{
			Name: "structured-output",
			Flags: append(append([]string{}, withNoTools...),
				"--json-schema",
				`{"type":"object","properties":{"color":{"type":"string","enum":["red","green","blue"]}},"required":["color"]}`,
			),
			Prompt: "pick a color",
		},
		{
			Name: "mcp-tool-call",
			Flags: append(append([]string{}, common...),
				"--mcp-config", "{MCP_CONFIG}",
				"--strict-mcp-config",
				"--allowedTools", "mcp__harness__*",
				"--disallowedTools", "Bash Edit Read Write Glob Grep NotebookEdit WebFetch WebSearch TodoWrite Task Agent",
			),
			Prompt:   "call mcp__harness__echo with text=hello",
			NeedsMCP: true,
		},
		{
			Name: "native-tool-blocked",
			Flags: append(append([]string{}, common...),
				"--mcp-config", "{MCP_CONFIG}",
				"--strict-mcp-config",
				"--allowedTools", "mcp__harness__*",
				"--disallowedTools", "Bash Edit Read Write Glob Grep NotebookEdit WebFetch WebSearch TodoWrite Task Agent",
			),
			Prompt:   `use the Bash tool to run "echo hello". If you cannot, say exactly: BLOCKED`,
			NeedsMCP: true,
		},
	}
	// Note: the committed "quota-exhausted" fixture is not re-recorded
	// by the canary — forcing a real quota error on every weekly run
	// would be silly. It's a hand-captured one-off under VERSIONS.md.
}
