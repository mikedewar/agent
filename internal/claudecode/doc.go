// Package claudecode is a version-aware adapter around the Claude Code CLI:
// it invokes `claude -p`, parses stream-json, and classifies errors
// including quota/usage-limit responses.
//
// This is Phase 0 / Spike S1 scope: a thin decoder + classifier + an
// invocation-contract type pinned to the CLI versions in VERSIONS.md.
// Higher-level behaviour (session loop, prompt builder, journaling) is
// built on top in Phase 1.
package claudecode
