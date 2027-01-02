package tools

import "errors"

// ErrDuplicateTool is returned by Registry.Register when a tool with
// the same name has already been added.
var ErrDuplicateTool = errors.New("registry: duplicate tool")

// ErrUnknownTool is returned by Registry.Validate/Get when the name
// is not in the catalog.
var ErrUnknownTool = errors.New("registry: unknown tool")

// ValidationError describes the first schema violation encountered
// when validating an input against a tool's schema. The message is
// safe to surface to Claude verbatim.
type ValidationError struct {
	Tool string
	Msg  string
}

func (e *ValidationError) Error() string {
	return "tools: " + e.Tool + ": " + e.Msg
}
