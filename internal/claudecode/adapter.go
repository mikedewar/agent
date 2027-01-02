package claudecode

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"syscall"
	"time"

	"github.com/mikedewar/agent/internal/clock"
)

// ErrNativeToolsReachable is returned by SelfTest when the CLI's
// system/init event advertises any native file or shell tool. The
// session refuses to start.
var ErrNativeToolsReachable = errors.New("claudecode: native file/shell tools reachable — refusing to start")

// Journal is the handoff point from adapter to session journal. Every
// decoded stream-json event is written in order. Phase 1's #9 wires the
// real journal; for unit tests a captureJournal is used.
type Journal interface {
	WriteEvent(Event) error
}

// AdapterConfig configures an Adapter. The fields are deliberately
// explicit: no globals, no environment reads at construction.
type AdapterConfig struct {
	// CLIVersion is checked against SupportedCLIVersions on every call.
	CLIVersion string

	// Clock is required; callers pass clock.System() in production.
	Clock clock.Clock

	// BinaryPath is the path to the `claude` binary. Defaults to
	// "claude" (looked up on PATH) if empty.
	BinaryPath string

	// ConfigDir is the per-session CLAUDE_CONFIG_DIR. Required.
	ConfigDir string

	// Journal, when non-nil, receives every decoded event in order.
	Journal Journal

	// ExtraEnv is appended to the spawned process environment after the
	// allow-listed block and CLAUDE_CONFIG_DIR. Used by tests to hand
	// the fakeclaude its scenario path.
	ExtraEnv []string
}

// Adapter is the per-session handle to the Claude Code CLI.
type Adapter struct {
	cfg AdapterConfig
}

// NewAdapter validates the config and returns an Adapter. It panics on
// programmer errors (missing clock, missing ConfigDir) because these are
// never a valid runtime state.
func NewAdapter(cfg AdapterConfig) *Adapter {
	if cfg.Clock == nil {
		panic("claudecode: NewAdapter requires a Clock (determinism rule)")
	}
	if cfg.ConfigDir == "" {
		panic("claudecode: NewAdapter requires a ConfigDir")
	}
	if cfg.CLIVersion == "" {
		cfg.CLIVersion = SupportedCLIVersions[0]
	}
	if cfg.BinaryPath == "" {
		cfg.BinaryPath = "claude"
	}
	return &Adapter{cfg: cfg}
}

// TurnRequest is one per-turn input.
type TurnRequest struct {
	// Prompt is piped to the CLI on stdin.
	Prompt string

	// Opts controls the CLI flag set for this turn.
	Opts TurnOptions

	// Timeout is the adapter's own per-turn deadline. Zero means no
	// adapter-level timeout (the caller's context is still honoured).
	Timeout time.Duration
}

// TurnResult is the outcome of one turn.
type TurnResult struct {
	Events         []Event
	Classification Classification

	// Stderr is the captured stderr from the CLI. Usually empty; on
	// classification errors it's what callers log.
	Stderr string

	// DecodeErrors accumulates per-line parse errors from
	// DecodeStreamTolerant. Non-empty ⇒ the stream had drift that the
	// weekly canary ought to catch.
	DecodeErrors []error
}

// Turn runs one turn. The prompt is piped to stdin, stream-json is read
// from stdout, decoded, optionally journaled, classified, and returned.
//
// Cancellation: the adapter kills the child process group on ctx.Done or
// the per-turn Timeout.
func (a *Adapter) Turn(ctx context.Context, req TurnRequest) (TurnResult, error) {
	args, err := BuildArgs(a.cfg.CLIVersion, req.Opts)
	if err != nil {
		return TurnResult{}, err
	}

	runCtx := ctx
	if req.Timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}

	cmd := exec.CommandContext(runCtx, a.cfg.BinaryPath, args...)
	cmd.Env = BuildEnv(EnvOptions{
		ConfigDir: a.cfg.ConfigDir,
		Extra:     a.cfg.ExtraEnv,
	})
	cmd.Stdin = bytes.NewReader([]byte(req.Prompt))

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	// Put the child in its own process group so cancellation kills the
	// whole tree — the CLI itself spawns a Node.js runtime and we don't
	// want orphans.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}

	runErr := cmd.Run()

	// Decode whatever we got — even on a partial stream.
	evs, decodeErrs, decodeErr := DecodeStreamTolerant(bytes.NewReader(stdout.Bytes()))
	if decodeErr != nil {
		decodeErrs = append(decodeErrs, decodeErr)
	}

	if a.cfg.Journal != nil {
		for _, ev := range evs {
			if err := a.cfg.Journal.WriteEvent(ev); err != nil {
				return TurnResult{
					Events:       evs,
					Stderr:       stderr.String(),
					DecodeErrors: decodeErrs,
				}, fmt.Errorf("claudecode: journal write: %w", err)
			}
		}
	}

	res := TurnResult{
		Events:         evs,
		Classification: ClassifyRun(evs),
		Stderr:         stderr.String(),
		DecodeErrors:   decodeErrs,
	}

	// If the context fired, surface that — callers want to know the
	// reason the turn stopped, even if we got some events.
	if ctxErr := ctx.Err(); ctxErr != nil {
		return res, ctxErr
	}
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return res, context.DeadlineExceeded
	}

	// A non-zero exit that we've already classified (quota/auth/fatal)
	// isn't an error — it's the classification. A non-zero exit WITH no
	// result event is Transient; also not an error returned from Turn,
	// callers read Classification.
	_ = runErr
	return res, nil
}

// SelfTestReport is the detailed result of SelfTest — used by callers
// that want to log the effective tool surface.
type SelfTestReport struct {
	OK             bool
	EffectiveTools []string
	Stderr         string
}

// SelfTestReport runs a short scripted invocation and inspects the
// CLI's reported tool surface. Used by the session actor at startup.
func (a *Adapter) SelfTestReport(ctx context.Context) (SelfTestReport, error) {
	res, err := a.Turn(ctx, TurnRequest{
		Prompt:  "self-test",
		Opts:    TurnOptions{ToolsEmpty: true, NoSessionPersistent: true},
		Timeout: 15 * time.Second,
	})
	if err != nil {
		return SelfTestReport{Stderr: res.Stderr}, err
	}

	var init *SystemInit
	for _, ev := range res.Events {
		if i, ok := ev.(*SystemInit); ok {
			init = i
			break
		}
	}
	if init == nil {
		return SelfTestReport{Stderr: res.Stderr}, errors.New("claudecode: self-test: no system/init event")
	}

	for _, tool := range init.Tools {
		if isBannedNative(tool) {
			return SelfTestReport{
				OK:             false,
				EffectiveTools: init.Tools,
				Stderr:         res.Stderr,
			}, fmt.Errorf("%w: %q", ErrNativeToolsReachable, tool)
		}
	}
	return SelfTestReport{
		OK:             true,
		EffectiveTools: init.Tools,
		Stderr:         res.Stderr,
	}, nil
}

// SelfTest is the fatal/non-fatal wrapper used on session start.
func (a *Adapter) SelfTest(ctx context.Context) error {
	_, err := a.SelfTestReport(ctx)
	return err
}

// isBannedNative reports whether a CLI-advertised tool name is in our
// banned native set. Case-sensitive: these are stable identifiers.
func isBannedNative(name string) bool {
	for _, banned := range DefaultDisallowedNative() {
		if banned == name {
			return true
		}
	}
	return false
}

// ensure io is used so future unexported helpers can import it cleanly.
var _ = io.EOF
