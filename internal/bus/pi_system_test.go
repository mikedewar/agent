//go:build pisystem

// Pi system (L2) tests for Spike S3 (#5). They take too long or need Pi
// resource measurements, so a plain `go test ./...` never runs them.
// `make test-pi` / nightly runs them with -tags pisystem.
package bus_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/mikedewar/agent/internal/testkit/embeddednats"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// TestPiJetStream_InProgressHoldsTwoHours is the real 2h hold. It's the
// outer bound the quota-wait state machine relies on. Nightly regression.
func TestPiJetStream_InProgressHoldsTwoHours(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping 2h hold under -short")
	}
	srv := embeddednats.Start(t)
	_, js := connectJS(t, srv.URL)

	const (
		subject  = "pi.inprogress.>"
		stream   = "PI_INPROGRESS_2H"
		consumer = "worker"
		ackWait  = 30 * time.Second
		hold     = 2*time.Hour + 5*time.Minute
	)

	mustCreateStream(t, js, jetstream.StreamConfig{
		Name:      stream,
		Subjects:  []string{subject},
		Retention: jetstream.WorkQueuePolicy,
		Storage:   jetstream.FileStorage,
	})

	ctx, cancel := context.WithTimeout(t.Context(), hold+30*time.Minute)
	defer cancel()
	cons, err := js.CreateOrUpdateConsumer(ctx, stream, jetstream.ConsumerConfig{
		Durable:   consumer,
		AckPolicy: jetstream.AckExplicitPolicy,
		AckWait:   ackWait,
	})
	if err != nil {
		t.Fatalf("CreateOrUpdateConsumer: %v", err)
	}
	if _, err := js.Publish(ctx, "pi.inprogress.one", []byte("hello")); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	msgs, err := cons.Fetch(1, jetstream.FetchMaxWait(5*time.Second))
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	var m jetstream.Msg
	for got := range msgs.Messages() {
		m = got
	}
	if m == nil {
		t.Fatal("no message")
	}

	ticker := time.NewTicker(ackWait / 2)
	done := time.After(hold)
	for keep := true; keep; {
		select {
		case <-ticker.C:
			if err := m.InProgress(); err != nil {
				t.Fatalf("InProgress during 2h hold: %v", err)
			}
		case <-done:
			ticker.Stop()
			keep = false
		}
	}

	if err := m.Ack(); err != nil {
		t.Fatalf("Ack after 2h: %v", err)
	}
}

// BenchmarkPiStreams_50Sessions measures the overhead of running 50 sessions
// worth of streams (inbox + journal per session => 100 streams) on a Pi 5.
// Captures RSS delta, open-file count, and startup wall time. Numbers land in
// deploy/pi/notes/jetstream-spike.md and seed docs/performance-budgets.md.
func BenchmarkPiStreams_50Sessions(b *testing.B) {
	const sessions = 50

	srv := embeddednats.Start(b)
	_, js := connectJS(b, srv.URL)

	ctx := context.Background()

	var m0 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m0)
	fd0 := countOpenFDs()
	start := time.Now()

	for i := 0; i < sessions; i++ {
		inbox := fmt.Sprintf("SESSION_INBOX_%03d", i)
		journal := fmt.Sprintf("SESSION_JOURNAL_%03d", i)
		if _, err := js.CreateStream(ctx, jetstream.StreamConfig{
			Name:     inbox,
			Subjects: []string{fmt.Sprintf("session.%03d.inbox.>", i)},
			Storage:  jetstream.FileStorage,
		}); err != nil {
			b.Fatalf("inbox[%d]: %v", i, err)
		}
		if _, err := js.CreateStream(ctx, jetstream.StreamConfig{
			Name:     journal,
			Subjects: []string{fmt.Sprintf("session.%03d.journal.>", i)},
			Storage:  jetstream.FileStorage,
		}); err != nil {
			b.Fatalf("journal[%d]: %v", i, err)
		}
	}

	elapsed := time.Since(start)
	var m1 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m1)
	fd1 := countOpenFDs()

	report := map[string]any{
		"sessions":          sessions,
		"streams":           sessions * 2,
		"elapsed_seconds":   elapsed.Seconds(),
		"heap_alloc_before": m0.HeapAlloc,
		"heap_alloc_after":  m1.HeapAlloc,
		"heap_alloc_delta":  m1.HeapAlloc - m0.HeapAlloc,
		"sys_before":        m0.Sys,
		"sys_after":         m1.Sys,
		"sys_delta":         m1.Sys - m0.Sys,
		"open_fds_before":   fd0,
		"open_fds_after":    fd1,
		"open_fds_delta":    fd1 - fd0,
		"goos":              runtime.GOOS,
		"goarch":            runtime.GOARCH,
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(report)
}

// countOpenFDs returns the number of entries under /proc/self/fd. Linux-only,
// which matches the pisystem build tag's target.
func countOpenFDs() int {
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return -1
	}
	return len(entries)
}

// Keep the nats import in play if a future assertion needs it directly.
var _ = nats.Header{}
