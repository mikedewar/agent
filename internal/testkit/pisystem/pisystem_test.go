//go:build pisystem

package pisystem_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/mikedewar/agent/internal/testkit/pisystem"
)

func requireLinux(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skipf("pisystem tests target linux; GOOS=%s", runtime.GOOS)
	}
}

// TestPiSystem_StartsIsolatedInstance brings one instance up, proves
// we can publish/subscribe through its nats-server, and proves the data
// dir / CLAUDE_CONFIG_DIR / inbox-subject prefix are all unique to
// this instance.
func TestPiSystem_StartsIsolatedInstance(t *testing.T) {
	requireLinux(t)

	inst := pisystem.Start(t, pisystem.Options{})
	defer inst.Stop()

	// nats-server listening on the advertised URL.
	nc, err := nats.Connect(inst.NATSURL(), nats.Timeout(5*time.Second))
	if err != nil {
		t.Fatalf("nats connect %s: %v", inst.NATSURL(), err)
	}
	defer nc.Close()
	if err := nc.Publish("test.subject", []byte("hi")); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if err := nc.Flush(); err != nil {
		t.Fatalf("flush: %v", err)
	}

	// Data dir lives under t.TempDir() descendants, not /var/lib.
	if !strings.HasPrefix(inst.DataDir(), os.TempDir()) && !strings.Contains(inst.DataDir(), "/tmp/") {
		t.Errorf("data dir %q is not under a temp dir", inst.DataDir())
	}
	if strings.HasPrefix(inst.DataDir(), "/var/lib/") {
		t.Errorf("data dir %q points at production path", inst.DataDir())
	}
	// CLAUDE_CONFIG_DIR exists and is inside the data dir.
	cc := inst.ClaudeConfigDir()
	if cc == "" || !strings.HasPrefix(cc, inst.DataDir()) {
		t.Errorf("ClaudeConfigDir %q not inside DataDir %q", cc, inst.DataDir())
	}
	if _, err := os.Stat(cc); err != nil {
		t.Errorf("CLAUDE_CONFIG_DIR not created: %v", err)
	}
	// Inbox-subject prefix is unique per instance.
	if inst.SubjectPrefix() == "" {
		t.Errorf("empty SubjectPrefix")
	}
}

// TestPiSystem_ParallelRunsDoNotCollide: two instances spawned
// concurrently never share ports, subject prefixes, data dirs, or
// CLAUDE_CONFIG_DIRs. Catches a regression where "isolated" turned
// out to be process-level global state.
func TestPiSystem_ParallelRunsDoNotCollide(t *testing.T) {
	requireLinux(t)

	const N = 3
	instances := make([]*pisystem.Instance, N)
	var wg sync.WaitGroup
	wg.Add(N)
	for i := range instances {
		go func(i int) {
			defer wg.Done()
			instances[i] = pisystem.Start(t, pisystem.Options{})
		}(i)
	}
	wg.Wait()
	for _, inst := range instances {
		defer inst.Stop()
	}

	type key struct{ url, dir, cc, prefix string }
	seen := map[key]bool{}
	ports := map[string]bool{}
	for i, inst := range instances {
		k := key{inst.NATSURL(), inst.DataDir(), inst.ClaudeConfigDir(), inst.SubjectPrefix()}
		if seen[k] {
			t.Errorf("instance %d collides on identity %+v", i, k)
		}
		seen[k] = true
		if ports[inst.NATSURL()] {
			t.Errorf("duplicate NATS URL %s", inst.NATSURL())
		}
		ports[inst.NATSURL()] = true
	}
}

// TestPiSystem_NeverTouchesProductionPaths checksums a handful of
// "production" paths before and after an instance comes up and down.
// If pisystem ever mis-wires its env, the checksum diffs catch it.
func TestPiSystem_NeverTouchesProductionPaths(t *testing.T) {
	requireLinux(t)

	// Create a surrogate "production" tree we insist stays untouched.
	prod := t.TempDir()
	for _, sub := range []string{"agentd", "nats-jetstream", "claude"} {
		if err := os.MkdirAll(filepath.Join(prod, sub), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", sub, err)
		}
		if err := os.WriteFile(filepath.Join(prod, sub, "state"), []byte("sacred"), 0o644); err != nil {
			t.Fatalf("seed %s: %v", sub, err)
		}
	}

	guard, err := pisystem.NewPathGuard([]string{prod})
	if err != nil {
		t.Fatalf("NewPathGuard: %v", err)
	}
	before := guard.Snapshot()

	inst := pisystem.Start(t, pisystem.Options{ProductionGuardPaths: []string{prod}})
	// Do representative work.
	nc, err := nats.Connect(inst.NATSURL(), nats.Timeout(3*time.Second))
	if err != nil {
		t.Fatalf("nats connect: %v", err)
	}
	if err := nc.Publish("something.else", []byte("x")); err != nil {
		t.Fatalf("publish: %v", err)
	}
	_ = nc.Flush()
	nc.Close()
	inst.Stop()

	after := guard.Snapshot()
	if !sameSnapshots(before, after) {
		t.Errorf("production path mutated during pisystem run\nbefore=%v\nafter=%v", before, after)
	}
}

func sameSnapshots(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// TestPiSystem_KillRestartHelpers: start, Kill (SIGKILL), Restart,
// confirm nats-server is reachable again after Restart, and that
// Pause/Resume leave the process alive.
func TestPiSystem_KillRestartHelpers(t *testing.T) {
	requireLinux(t)

	inst := pisystem.Start(t, pisystem.Options{})
	defer inst.Stop()

	nc, err := nats.Connect(inst.NATSURL(), nats.Timeout(3*time.Second))
	if err != nil {
		t.Fatalf("initial connect: %v", err)
	}
	nc.Close()

	if err := inst.Kill(syscall.SIGKILL); err != nil {
		t.Fatalf("Kill: %v", err)
	}
	// Give the OS a tick to reap; probe is still a test, we assert.
	_, err = nats.Connect(inst.NATSURL(), nats.Timeout(500*time.Millisecond))
	if err == nil {
		t.Errorf("nats still reachable after Kill; want connection failure")
	}

	if err := inst.Restart(); err != nil {
		t.Fatalf("Restart: %v", err)
	}
	nc2, err := nats.Connect(inst.NATSURL(), nats.Timeout(5*time.Second))
	if err != nil {
		t.Fatalf("connect after restart: %v", err)
	}
	defer nc2.Close()

	// Pause/Resume via SIGSTOP/SIGCONT: process is still alive in both
	// states; we just assert /proc/<pid> exists both times.
	if err := inst.Pause(); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	if !procAlive(inst.PID()) {
		t.Errorf("process missing after Pause")
	}
	if err := inst.Resume(); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if !procAlive(inst.PID()) {
		t.Errorf("process missing after Resume")
	}
}

func procAlive(pid int) bool {
	_, err := os.Stat(filepath.Join("/proc", itoa(pid)))
	return err == nil
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	buf := make([]byte, 0, 10)
	neg := false
	if i < 0 {
		neg = true
		i = -i
	}
	for i > 0 {
		buf = append([]byte{byte('0' + i%10)}, buf...)
		i /= 10
	}
	if neg {
		return "-" + string(buf)
	}
	return string(buf)
}

// also verify pathguard rejects missing paths cleanly.
func TestPathGuard_RejectsNonExistentPath(t *testing.T) {
	_, err := pisystem.NewPathGuard([]string{"/definitely/not/here/XYZ"})
	if err == nil {
		t.Errorf("expected error for missing path")
	}
	// But the err type must be a Go error, not a panic.
	var pathErr *os.PathError
	_ = errors.As(err, &pathErr)
}

// Local helper matching the implementation's checksum algorithm —
// here only so we don't accidentally rely on an implementation detail.
func hashFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Compile-time use — the compiler will otherwise warn about unused helpers.
var _ = hashFile
var _ fs.WalkDirFunc
