package tools_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/mikedewar/agent/internal/tools"
)

// TestPolicy_DenyByDefault: the zero-value policy (DenyAll) refuses
// every call regardless of session/tool/input.
func TestPolicy_DenyByDefault(t *testing.T) {
	t.Parallel()
	p := tools.DenyAll{}
	err := p.Allow(context.Background(), "s1", "read_file", json.RawMessage(`{}`))
	if !errors.Is(err, tools.ErrDenied) {
		t.Errorf("DenyAll.Allow = %v, want ErrDenied", err)
	}
}

// TestPolicy_AllowList permits what is present in the table and denies
// anything missing.
func TestPolicy_AllowList(t *testing.T) {
	t.Parallel()
	p := tools.AllowList{
		Sessions: map[string]map[string]bool{
			"s1": {"read_file": true},
		},
	}
	if err := p.Allow(context.Background(), "s1", "read_file", nil); err != nil {
		t.Errorf("Allow(s1, read_file) = %v, want nil", err)
	}
	if err := p.Allow(context.Background(), "s1", "run_command", nil); !errors.Is(err, tools.ErrDenied) {
		t.Errorf("Allow(s1, run_command) = %v, want ErrDenied", err)
	}
	if err := p.Allow(context.Background(), "s2", "read_file", nil); !errors.Is(err, tools.ErrDenied) {
		t.Errorf("Allow(s2, read_file) = %v, want ErrDenied", err)
	}
}

// TestPolicy_SessionCannotWidenOwnPermissions: nothing in the input
// payload may be used by the policy to grant permission — the AllowList
// ignores input entirely. Concretely: if s2 is not in the table, no
// clever argument can make Allow say yes.
func TestPolicy_SessionCannotWidenOwnPermissions(t *testing.T) {
	t.Parallel()
	p := tools.AllowList{
		Sessions: map[string]map[string]bool{
			"s1": {"read_file": true},
		},
	}
	sneaky := json.RawMessage(`{"grant":"admin","impersonate":"s1"}`)
	err := p.Allow(context.Background(), "s2", "read_file", sneaky)
	if !errors.Is(err, tools.ErrDenied) {
		t.Errorf("Allow(s2 with sneaky input) = %v, want ErrDenied", err)
	}
}
