//go:build pisystem

// Package pisystem starts real nats-server (and, in later phases,
// agentd service) processes on the Pi with per-run isolation. It's the
// test-side entry point for L2 Pi system tests (`make test-pi`) and
// the nightly chaos suite.
//
// Every Instance picks random free ports, a fresh data dir under
// t.TempDir(), a unique subject prefix and its own CLAUDE_CONFIG_DIR.
// A ProductionGuardPaths option asserts a configured set of paths
// doesn't change during the Instance's lifetime.
//
// See plan/testing-strategy.md § Pi-side runs and issue #58.
package pisystem

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"testing"
	"time"
)

// Options tunes a single Instance.
type Options struct {
	// ProductionGuardPaths, if set, snapshots each listed path at
	// Start and re-checks it at Stop. The test fails with a diff
	// if anything mutated.
	ProductionGuardPaths []string
	// StartTimeout caps the wall-clock Start waits for nats-server
	// to listen. Zero means 10s.
	StartTimeout time.Duration
}

// Instance is a live isolated Pi test environment.
type Instance struct {
	tb testing.TB

	dataDir   string
	configDir string
	natsURL   string
	host      string
	port      int
	prefix    string

	natsBin  string
	natsCmd  *exec.Cmd
	natsPID  int
	natsConf string

	guard *PathGuard

	mu      sync.Mutex
	stopped bool
}

// Start brings an Instance up and registers Stop with t.Cleanup.
// It skips the test on non-linux hosts: L2 is a Pi target.
func Start(tb testing.TB, opts Options) *Instance {
	tb.Helper()
	if runtime.GOOS != "linux" {
		tb.Skipf("pisystem: linux-only, GOOS=%s", runtime.GOOS)
	}

	timeout := opts.StartTimeout
	if timeout == 0 {
		timeout = 10 * time.Second
	}

	dataDir := tb.TempDir()
	configDir := filepath.Join(dataDir, "claude-config")
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		tb.Fatalf("pisystem: mkdir CLAUDE_CONFIG_DIR: %v", err)
	}
	storeDir := filepath.Join(dataDir, "jetstream")
	if err := os.MkdirAll(storeDir, 0o755); err != nil {
		tb.Fatalf("pisystem: mkdir store: %v", err)
	}

	port, err := freePort()
	if err != nil {
		tb.Fatalf("pisystem: freePort: %v", err)
	}
	prefix, err := randomPrefix()
	if err != nil {
		tb.Fatalf("pisystem: randomPrefix: %v", err)
	}

	bin, err := ensureNATSBinary()
	if err != nil {
		tb.Fatalf("pisystem: build nats-server: %v", err)
	}

	confPath := filepath.Join(dataDir, "nats-server.conf")
	if err := writeNATSConf(confPath, "127.0.0.1", port, storeDir); err != nil {
		tb.Fatalf("pisystem: write nats conf: %v", err)
	}

	inst := &Instance{
		tb:        tb,
		dataDir:   dataDir,
		configDir: configDir,
		host:      "127.0.0.1",
		port:      port,
		natsURL:   fmt.Sprintf("nats://127.0.0.1:%d", port),
		prefix:    prefix,
		natsBin:   bin,
		natsConf:  confPath,
	}

	if len(opts.ProductionGuardPaths) > 0 {
		g, err := NewPathGuard(opts.ProductionGuardPaths)
		if err != nil {
			tb.Fatalf("pisystem: PathGuard: %v", err)
		}
		inst.guard = g
	}

	if err := inst.startNATS(timeout); err != nil {
		tb.Fatalf("pisystem: start nats-server: %v", err)
	}

	tb.Cleanup(inst.Stop)
	return inst
}

// Stop tears the Instance down. Safe to call twice.
func (i *Instance) Stop() {
	i.mu.Lock()
	if i.stopped {
		i.mu.Unlock()
		return
	}
	i.stopped = true
	cmd := i.natsCmd
	i.mu.Unlock()

	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	}

	if i.guard != nil {
		after := i.guard.Snapshot()
		if diff := i.guard.diff(after); diff != "" {
			i.tb.Errorf("pisystem: production path mutated during run:\n%s", diff)
		}
	}
}

// Accessors.
func (i *Instance) NATSURL() string         { return i.natsURL }
func (i *Instance) DataDir() string         { return i.dataDir }
func (i *Instance) ClaudeConfigDir() string { return i.configDir }
func (i *Instance) SubjectPrefix() string   { return i.prefix }
func (i *Instance) PID() int                { i.mu.Lock(); defer i.mu.Unlock(); return i.natsPID }

// Kill sends sig to the nats-server process.
func (i *Instance) Kill(sig syscall.Signal) error {
	i.mu.Lock()
	cmd := i.natsCmd
	i.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return errors.New("pisystem: nats-server not running")
	}
	if err := cmd.Process.Signal(sig); err != nil {
		return err
	}
	// Wait for the process to actually leave so follow-up probes
	// aren't racing. Don't reap i.natsCmd — Restart re-sets it.
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
	return nil
}

// Restart brings nats-server back up on the same port and store dir.
func (i *Instance) Restart() error {
	return i.startNATS(10 * time.Second)
}

// Pause sends SIGSTOP.
func (i *Instance) Pause() error { return i.signal(syscall.SIGSTOP) }

// Resume sends SIGCONT.
func (i *Instance) Resume() error { return i.signal(syscall.SIGCONT) }

func (i *Instance) signal(sig syscall.Signal) error {
	i.mu.Lock()
	cmd := i.natsCmd
	i.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return errors.New("pisystem: nats-server not running")
	}
	return cmd.Process.Signal(sig)
}

func (i *Instance) startNATS(timeout time.Duration) error {
	cmd := exec.Command(i.natsBin, "-c", i.natsConf)
	cmd.Env = append(os.Environ(), "GOGC=50")
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start: %w", err)
	}

	i.mu.Lock()
	i.natsCmd = cmd
	i.natsPID = cmd.Process.Pid
	i.mu.Unlock()

	// Wait for the TCP port to accept connections.
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("%s:%d", i.host, i.port), 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	return fmt.Errorf("nats-server did not listen on %s:%d within %s", i.host, i.port, timeout)
}

func writeNATSConf(path, host string, port int, storeDir string) error {
	// Minimal conf: JetStream on, random port disabled (fixed port), no
	// cluster, no monitoring. Everything else defaults.
	conf := fmt.Sprintf(`
host: "%s"
port: %d
jetstream {
  store_dir: "%s"
  max_memory_store: 64MB
  max_file_store: 512MB
}
`, host, port, storeDir)
	return os.WriteFile(path, []byte(conf), 0o644)
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func randomPrefix() (string, error) {
	var buf [6]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return "agent-pi-" + hex.EncodeToString(buf[:]), nil
}

// --- nats-server binary cache ---

var (
	natsBuildOnce sync.Once
	natsBuildPath string
	natsBuildErr  error
)

// ensureNATSBinary builds the vendored nats-server once per test
// process and caches it under os.TempDir(). Subsequent Start() calls
// reuse the same binary. Build output is deterministic enough that
// cache invalidation by Go-toolchain version is sufficient.
func ensureNATSBinary() (string, error) {
	natsBuildOnce.Do(func() {
		dir := filepath.Join(os.TempDir(), fmt.Sprintf("agentd-pisystem-nats-%s", runtime.Version()))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			natsBuildErr = err
			return
		}
		out := filepath.Join(dir, "nats-server")
		if _, err := os.Stat(out); err == nil {
			natsBuildPath = out
			return
		}
		repoRoot, err := findRepoRoot()
		if err != nil {
			natsBuildErr = err
			return
		}
		cmd := exec.Command("go", "build", "-o", out, "github.com/nats-io/nats-server/v2")
		cmd.Dir = repoRoot
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			natsBuildErr = fmt.Errorf("go build nats-server: %w (%s)", err, stderr.String())
			return
		}
		natsBuildPath = out
	})
	return natsBuildPath, natsBuildErr
}

// findRepoRoot walks up from this file until it finds a go.mod,
// giving `go build` a module context it can resolve nats-server in.
func findRepoRoot() (string, error) {
	_, this, _, _ := runtime.Caller(0)
	dir := filepath.Dir(this)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("go.mod not found upward from pisystem package")
		}
		dir = parent
	}
}

// --- PathGuard ---

// PathGuard snapshots the file contents of a set of paths so tests
// can prove they weren't touched. Files are hashed with SHA-256.
type PathGuard struct {
	roots []string
	base  map[string]string
}

// NewPathGuard snapshots now and returns a guard. It errors if any
// listed root is missing or unreadable.
func NewPathGuard(paths []string) (*PathGuard, error) {
	g := &PathGuard{roots: append([]string(nil), paths...)}
	snap, err := hashPaths(paths)
	if err != nil {
		return nil, err
	}
	g.base = snap
	return g, nil
}

// Snapshot returns the current hash map across the configured roots.
func (g *PathGuard) Snapshot() map[string]string {
	snap, err := hashPaths(g.roots)
	if err != nil {
		// Best-effort: return the partial map. Diff will surface
		// the discrepancy.
		return snap
	}
	return snap
}

// diff returns a human-readable diff of base vs. current. Empty
// string means no change.
func (g *PathGuard) diff(current map[string]string) string {
	var b bytes.Buffer
	for k, v := range g.base {
		if cv, ok := current[k]; !ok {
			fmt.Fprintf(&b, "  missing: %s\n", k)
		} else if cv != v {
			fmt.Fprintf(&b, "  changed: %s (%s -> %s)\n", k, short(v), short(cv))
		}
	}
	for k := range current {
		if _, ok := g.base[k]; !ok {
			fmt.Fprintf(&b, "  added:   %s\n", k)
		}
	}
	return b.String()
}

func short(h string) string {
	if len(h) < 12 {
		return h
	}
	return h[:12]
}

// hashPaths walks each root and hashes every regular file.
func hashPaths(roots []string) (map[string]string, error) {
	out := map[string]string{}
	for _, root := range roots {
		info, err := os.Stat(root)
		if err != nil {
			return nil, fmt.Errorf("pisystem: stat %s: %w", root, err)
		}
		if !info.IsDir() {
			h, err := hashFile(root)
			if err != nil {
				return nil, err
			}
			out[root] = h
			continue
		}
		if err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.Type().IsRegular() {
				return nil
			}
			h, err := hashFile(p)
			if err != nil {
				return err
			}
			out[p] = h
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func hashFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
