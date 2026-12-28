// Package claudecode is a version-aware adapter around the Claude Code CLI:
// it invokes `claude -p`, parses stream-json, and classifies errors
// including quota/usage-limit responses.
package claudecode
