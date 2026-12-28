// Package quota is the per-service local state machine that pauses work when
// Claude reports a usage limit and resumes when the limit clears. No shared
// control messages.
package quota
