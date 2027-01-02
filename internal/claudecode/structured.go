package claudecode

import (
	"encoding/json"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
)

// ValidateStructuredOutput checks that payload conforms to schemaJSON.
// schemaJSON is the raw JSON string passed to `--json-schema`; payload is
// the decoded object from a StructuredOutput tool_use.Input.
func ValidateStructuredOutput(schemaJSON json.RawMessage, payload any) error {
	var sch jsonschema.Schema
	if err := json.Unmarshal(schemaJSON, &sch); err != nil {
		return fmt.Errorf("claudecode: parse schema: %w", err)
	}
	resolved, err := sch.Resolve(nil)
	if err != nil {
		return fmt.Errorf("claudecode: resolve schema: %w", err)
	}
	if err := resolved.Validate(payload); err != nil {
		return fmt.Errorf("claudecode: payload violates schema: %w", err)
	}
	return nil
}
