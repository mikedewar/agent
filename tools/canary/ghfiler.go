package canary

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

// GHCommandRunner is what GHIssueFiler uses to invoke the `gh` CLI.
// Pulled behind an interface so tests can drive the filer end-to-end
// without actually shelling out — see ghfiler_test.go.
type GHCommandRunner interface {
	Run(ctx context.Context, args []string, stdin []byte) ([]byte, []byte, error)
}

// ExecGH shells out to the system `gh` binary. The weekly canary
// uses this at runtime; L0 tests substitute a fake.
type ExecGH struct{ Binary string }

// Run implements GHCommandRunner by invoking `gh` with argv and
// returning stdout, stderr, and any exec error.
func (e *ExecGH) Run(ctx context.Context, args []string, stdin []byte) ([]byte, []byte, error) {
	bin := e.Binary
	if bin == "" {
		bin = "gh"
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	if len(stdin) > 0 {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

// GHIssueFiler files or updates one GitHub issue per label. It
// searches for an open issue with the given label and title prefix:
// if one exists, it comments on it; otherwise it creates a new one.
// The one-issue-per-label invariant keeps the canary from flooding
// the tracker on a sustained drift.
type GHIssueFiler struct {
	Repo   string // "owner/repo"; defaults to the current git remote
	Runner GHCommandRunner
}

// ghIssueSummary is the shape of each item in `gh issue list --json`.
type ghIssueSummary struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
}

// FindOrCreate searches for an open issue with the given label whose
// title equals `title`; if none exists it creates one with body, and
// if one does it posts body as a comment instead.
func (f *GHIssueFiler) FindOrCreate(ctx context.Context, label, title, body string) error {
	if f.Runner == nil {
		return fmt.Errorf("GHIssueFiler: Runner is nil")
	}
	listArgs := []string{"issue", "list", "--state", "open", "--label", label, "--json", "number,title", "--limit", "100"}
	if f.Repo != "" {
		listArgs = append(listArgs, "--repo", f.Repo)
	}
	stdout, stderr, err := f.Runner.Run(ctx, listArgs, nil)
	if err != nil {
		return fmt.Errorf("gh issue list: %w (stderr=%s)", err, strings.TrimSpace(string(stderr)))
	}
	var existing []ghIssueSummary
	if len(bytes.TrimSpace(stdout)) > 0 {
		if err := json.Unmarshal(stdout, &existing); err != nil {
			return fmt.Errorf("parse gh issue list: %w", err)
		}
	}
	for _, it := range existing {
		if it.Title == title {
			args := []string{"issue", "comment", fmt.Sprintf("%d", it.Number), "--body-file", "-"}
			if f.Repo != "" {
				args = append(args, "--repo", f.Repo)
			}
			_, stderr, err := f.Runner.Run(ctx, args, []byte(body))
			if err != nil {
				return fmt.Errorf("gh issue comment: %w (stderr=%s)", err, strings.TrimSpace(string(stderr)))
			}
			return nil
		}
	}
	args := []string{"issue", "create", "--label", label, "--title", title, "--body-file", "-"}
	if f.Repo != "" {
		args = append(args, "--repo", f.Repo)
	}
	_, stderr, err = f.Runner.Run(ctx, args, []byte(body))
	if err != nil {
		return fmt.Errorf("gh issue create: %w (stderr=%s)", err, strings.TrimSpace(string(stderr)))
	}
	return nil
}
