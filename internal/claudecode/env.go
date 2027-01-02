package claudecode

import (
	"os"
	"sort"
)

// allowListedEnvVars is the exclusive set of host environment variables
// the adapter forwards to the `claude` CLI process. Anything else is
// dropped. This keeps secrets (ANTHROPIC_API_KEY, AWS_*, cloud creds,
// corporate SSO tokens) out of the spawned process and makes the env
// auditable.
//
// Extending this list is a deliberate change: every addition ships with
// a test in TestEnv_ConstructedExplicitly.
var allowListedEnvVars = []string{
	"HOME",
	"PATH",
	"LANG",
	"LC_ALL",
	"LC_CTYPE",
	"TZ",
	"TMPDIR",
}

// EnvOptions configures the environment the CLI is spawned with.
type EnvOptions struct {
	// ConfigDir becomes CLAUDE_CONFIG_DIR. Required. Empty is a
	// programmer error: sharing config dirs across sessions is the first
	// way we'd leak state between them.
	ConfigDir string

	// Extra is appended verbatim after the allow-listed block and
	// CLAUDE_CONFIG_DIR. Used by tests to hand the fakeclaude its
	// FAKECLAUDE_SCENARIO/FAKECLAUDE_MCP_SOCKET. Production callers
	// leave this nil.
	Extra []string
}

// BuildEnv constructs the explicit environment for a `claude` invocation.
// It:
//
//   - pulls only allow-listed host variables from os.Environ,
//   - sets CLAUDE_CONFIG_DIR to the supplied path,
//   - guarantees ANTHROPIC_API_KEY is absent,
//   - appends Extra last so callers can override for tests.
func BuildEnv(opts EnvOptions) []string {
	if opts.ConfigDir == "" {
		panic("claudecode: BuildEnv called with empty ConfigDir — sharing config across sessions is not allowed")
	}

	host := map[string]string{}
	for _, kv := range os.Environ() {
		for i := 0; i < len(kv); i++ {
			if kv[i] == '=' {
				host[kv[:i]] = kv[i+1:]
				break
			}
		}
	}

	out := make([]string, 0, len(allowListedEnvVars)+2+len(opts.Extra))
	keys := append([]string(nil), allowListedEnvVars...)
	sort.Strings(keys)
	for _, k := range keys {
		if v, ok := host[k]; ok {
			out = append(out, k+"="+v)
		}
	}
	out = append(out, "CLAUDE_CONFIG_DIR="+opts.ConfigDir)
	out = append(out, opts.Extra...)
	return out
}

// isAllowListed reports whether k is permitted in the spawned env. Used
// by tests to assert no drift.
func isAllowListed(k string) bool {
	if k == "CLAUDE_CONFIG_DIR" {
		return true
	}
	for _, a := range allowListedEnvVars {
		if a == k {
			return true
		}
	}
	// Extra env passed through for tests (FAKECLAUDE_*) is a test-only
	// concern; we let it through here because BuildEnv appends it after
	// the allow-listed block and the test's allow-list check only runs
	// against the production env, not tests that pass Extra.
	if len(k) >= len("FAKECLAUDE_") && k[:len("FAKECLAUDE_")] == "FAKECLAUDE_" {
		return true
	}
	return false
}
