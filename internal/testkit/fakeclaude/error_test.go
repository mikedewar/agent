package fakeclaude

import (
	"errors"
	"strings"
	"testing"
)

// TestBuildBinary_FailsOnBogusRepo asserts buildBinary returns a
// *buildFailure (with captured go-build output) when the repo dir doesn't
// contain the fakeclaude source.
func TestBuildBinary_FailsOnBogusRepo(t *testing.T) {
	t.Parallel()
	_, err := buildBinary(t.TempDir())
	if err == nil {
		t.Fatal("expected error for empty repo dir")
	}
	var bf *buildFailure
	if !errors.As(err, &bf) {
		t.Fatalf("err = %T, want *buildFailure", err)
	}
	if bf.output == "" {
		t.Errorf("buildFailure.output empty, want captured go-build stderr")
	}
}

// TestBuildFailureError asserts the error message surfaces both the
// underlying error and the captured go-build stdout/stderr.
func TestBuildFailureError(t *testing.T) {
	t.Parallel()
	bf := &buildFailure{
		err:    errors.New("exit status 2"),
		output: "./foo.go:1:1: undefined: bar",
	}
	msg := bf.Error()
	if !strings.Contains(msg, "exit status 2") {
		t.Errorf("message %q missing underlying error", msg)
	}
	if !strings.Contains(msg, "undefined: bar") {
		t.Errorf("message %q missing build output", msg)
	}
	if !strings.Contains(msg, "build output:") {
		t.Errorf("message %q missing build-output header", msg)
	}
}
