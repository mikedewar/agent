package tools

import (
	"context"
	"encoding/json"
	"errors"
)

// Policy decides whether a (session, tool, input) triple may execute.
// The worker consults Policy AFTER schema validation and BEFORE running
// the handler.
//
// Deny-by-default: DenyAll rejects every call. A concrete policy (or
// AllowList) must be installed for anything to execute.
type Policy interface {
	Allow(ctx context.Context, sessionID string, toolName string, input json.RawMessage) error
}

// ErrDenied is returned by Policy implementations when the call is not
// permitted. Callers should wrap it if they need to add context; the
// sentinel is kept simple so tests (and the worker's classifier) can
// match it with errors.Is.
var ErrDenied = errors.New("policy: denied")

// DenyAll is the default policy. Every call is refused.
type DenyAll struct{}

// Allow always returns ErrDenied.
func (DenyAll) Allow(context.Context, string, string, json.RawMessage) error {
	return ErrDenied
}

// AllowList permits any (session, tool) pair present in Sessions[session][tool].
// Missing session or missing tool falls through to deny.
//
// AllowList deliberately ignores input — no argument in a tool call can
// grant permission to a session that is not already listed. Policy
// grants are made out of band, not by the caller.
type AllowList struct {
	Sessions map[string]map[string]bool
}

// Allow checks the lookup table; no input-shape logic lives here.
func (a AllowList) Allow(_ context.Context, sessionID, toolName string, _ json.RawMessage) error {
	if a.Sessions == nil {
		return ErrDenied
	}
	tools, ok := a.Sessions[sessionID]
	if !ok {
		return ErrDenied
	}
	if !tools[toolName] {
		return ErrDenied
	}
	return nil
}
