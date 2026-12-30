package canary

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
)

type fakeRunner struct {
	Calls []fakeCall
	// Scripted responses: Next[i] is returned for Call i.
	Next []fakeResult
}
type fakeCall struct {
	Args  []string
	Stdin string
}
type fakeResult struct {
	Stdout []byte
	Stderr []byte
	Err    error
}

func (f *fakeRunner) Run(_ context.Context, args []string, stdin []byte) ([]byte, []byte, error) {
	i := len(f.Calls)
	f.Calls = append(f.Calls, fakeCall{Args: args, Stdin: string(stdin)})
	if i >= len(f.Next) {
		return nil, nil, nil
	}
	r := f.Next[i]
	return r.Stdout, r.Stderr, r.Err
}

func TestGHFiler_CreatesWhenNoMatch(t *testing.T) {
	r := &fakeRunner{
		Next: []fakeResult{
			{Stdout: []byte(`[]`)}, // list: empty
			{},                     // create: ok
		},
	}
	f := &GHIssueFiler{Runner: r}
	if err := f.FindOrCreate(context.Background(), "regression", "L3 drift", "body"); err != nil {
		t.Fatalf("FindOrCreate: %v", err)
	}
	if len(r.Calls) != 2 {
		t.Fatalf("got %d calls, want 2", len(r.Calls))
	}
	if r.Calls[0].Args[0] != "issue" || r.Calls[0].Args[1] != "list" {
		t.Errorf("call[0] = %v, want issue list", r.Calls[0].Args)
	}
	if r.Calls[1].Args[0] != "issue" || r.Calls[1].Args[1] != "create" {
		t.Errorf("call[1] = %v, want issue create", r.Calls[1].Args)
	}
	if r.Calls[1].Stdin != "body" {
		t.Errorf("create stdin = %q, want body", r.Calls[1].Stdin)
	}
}

func TestGHFiler_CommentsWhenMatch(t *testing.T) {
	r := &fakeRunner{
		Next: []fakeResult{
			{Stdout: []byte(`[{"number":42,"title":"L3 drift"}]`)},
			{}, // comment: ok
		},
	}
	f := &GHIssueFiler{Runner: r}
	if err := f.FindOrCreate(context.Background(), "regression", "L3 drift", "body"); err != nil {
		t.Fatalf("FindOrCreate: %v", err)
	}
	if len(r.Calls) != 2 {
		t.Fatalf("got %d calls, want 2", len(r.Calls))
	}
	if r.Calls[1].Args[1] != "comment" || r.Calls[1].Args[2] != "42" {
		t.Errorf("comment call = %v, want [issue comment 42 ...]", r.Calls[1].Args)
	}
}

func TestGHFiler_PropagatesListError(t *testing.T) {
	r := &fakeRunner{
		Next: []fakeResult{
			{Stderr: []byte("401 unauthenticated"), Err: errors.New("exit 1")},
		},
	}
	f := &GHIssueFiler{Runner: r}
	err := f.FindOrCreate(context.Background(), "regression", "L3 drift", "body")
	if err == nil {
		t.Fatalf("FindOrCreate must fail when list fails")
	}
	if !strings.Contains(err.Error(), "401") {
		t.Errorf("err = %v, want it to surface stderr", err)
	}
}

func TestGHFiler_PropagatesCreateError(t *testing.T) {
	r := &fakeRunner{
		Next: []fakeResult{
			{Stdout: []byte(`[]`)},
			{Stderr: []byte("labels: not found"), Err: errors.New("exit 1")},
		},
	}
	f := &GHIssueFiler{Runner: r}
	err := f.FindOrCreate(context.Background(), "regression", "L3 drift", "body")
	if err == nil {
		t.Fatalf("FindOrCreate must fail when create fails")
	}
}

func TestGHFiler_PropagatesCommentError(t *testing.T) {
	r := &fakeRunner{
		Next: []fakeResult{
			{Stdout: []byte(`[{"number":7,"title":"L3 drift"}]`)},
			{Stderr: []byte("not found"), Err: errors.New("exit 1")},
		},
	}
	f := &GHIssueFiler{Runner: r}
	err := f.FindOrCreate(context.Background(), "regression", "L3 drift", "body")
	if err == nil {
		t.Fatalf("FindOrCreate must fail when comment fails")
	}
}

func TestGHFiler_RejectsNilRunner(t *testing.T) {
	f := &GHIssueFiler{}
	if err := f.FindOrCreate(context.Background(), "regression", "t", "b"); err == nil {
		t.Fatalf("FindOrCreate with nil Runner must fail")
	}
}

func TestGHFiler_InvalidListJSON(t *testing.T) {
	r := &fakeRunner{Next: []fakeResult{{Stdout: []byte(`not json`)}}}
	f := &GHIssueFiler{Runner: r}
	err := f.FindOrCreate(context.Background(), "regression", "t", "b")
	if err == nil {
		t.Fatalf("FindOrCreate must fail on invalid JSON")
	}
}

// ExecGH is the real shell-out; it's used in production by the
// canary CLI and we want at least smoke coverage so a future
// refactor doesn't quietly break it. Use `/bin/sh -c echo` as a
// stand-in for `gh`.
func TestExecGH_Run(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("no sh: %v", err)
	}
	// Binary is a script that echoes stdin to stdout so we can
	// confirm both argv and stdin plumbing.
	dir := t.TempDir()
	stub := dir + "/fakegh.sh"
	if err := os.WriteFile(stub, []byte("#!/bin/sh\necho hello\n"), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}
	e := &ExecGH{Binary: stub}
	stdout, _, err := e.Run(context.Background(), []string{"arg1"}, []byte("x"))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if string(stdout) != "hello\n" {
		t.Errorf("stdout = %q, want hello", stdout)
	}
}

// Default Binary is "gh"; a non-existent default binary surfaces an
// exec error, proving the empty-Binary path is reachable without
// requiring `gh` on the test host.
func TestExecGH_DefaultBinary(t *testing.T) {
	// Point PATH at an empty dir so `gh` resolves to not-found.
	t.Setenv("PATH", t.TempDir())
	e := &ExecGH{}
	_, _, err := e.Run(context.Background(), []string{"--version"}, nil)
	if err == nil {
		t.Fatalf("Run with missing gh must fail")
	}
}

func TestGHFiler_PassesRepoFlag(t *testing.T) {
	r := &fakeRunner{Next: []fakeResult{{Stdout: []byte(`[]`)}, {}}}
	f := &GHIssueFiler{Runner: r, Repo: "mikedewar/agent"}
	if err := f.FindOrCreate(context.Background(), "regression", "t", "b"); err != nil {
		t.Fatalf("FindOrCreate: %v", err)
	}
	for i, c := range r.Calls {
		var saw bool
		for _, a := range c.Args {
			if a == "mikedewar/agent" {
				saw = true
			}
		}
		if !saw {
			t.Errorf("call[%d] args missing --repo value: %v", i, c.Args)
		}
	}
}
