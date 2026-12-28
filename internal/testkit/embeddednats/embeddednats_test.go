package embeddednats_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mikedewar/agent/internal/testkit/embeddednats"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// TestEmbeddedNATS_StartsJetStreamOnRandomPort starts a server on a random
// port, confirms it reports a real tcp URL, and confirms JetStream is enabled.
func TestEmbeddedNATS_StartsJetStreamOnRandomPort(t *testing.T) {
	t.Parallel()

	srv := embeddednats.Start(t)
	if srv.URL == "" {
		t.Fatal("empty server URL")
	}
	nc, err := nats.Connect(srv.URL, nats.Timeout(2*time.Second))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatalf("jetstream.New: %v", err)
	}
	if _, err := js.AccountInfo(t.Context()); err != nil {
		t.Fatalf("js.AccountInfo: %v", err)
	}
}

// TestEmbeddedNATS_ParallelServersAreIsolated proves two servers started in
// parallel pick different ports and different store directories, and a stream
// created on one is not visible on the other.
func TestEmbeddedNATS_ParallelServersAreIsolated(t *testing.T) {
	t.Parallel()

	a := embeddednats.Start(t)
	b := embeddednats.Start(t)
	if a.URL == b.URL {
		t.Fatalf("expected different URLs, both got %q", a.URL)
	}
	if a.StoreDir == b.StoreDir {
		t.Fatalf("expected different store dirs, both got %q", a.StoreDir)
	}

	ncA, _ := nats.Connect(a.URL)
	defer ncA.Close()
	jsA, _ := jetstream.New(ncA)
	if _, err := jsA.CreateStream(t.Context(), jetstream.StreamConfig{
		Name:     "ISOLATION_A",
		Subjects: []string{"a.>"},
	}); err != nil {
		t.Fatalf("create stream on A: %v", err)
	}

	ncB, _ := nats.Connect(b.URL)
	defer ncB.Close()
	jsB, _ := jetstream.New(ncB)
	if _, err := jsB.Stream(t.Context(), "ISOLATION_A"); err == nil {
		t.Fatal("stream ISOLATION_A should not be visible on server B")
	}
}

// TestEmbeddedNATS_CleanupStopsServerAndRemovesStore invokes Close explicitly
// (rather than relying on t.Cleanup) and checks the server stops accepting
// connections and the store directory is gone.
func TestEmbeddedNATS_CleanupStopsServerAndRemovesStore(t *testing.T) {
	t.Parallel()

	srv := embeddednats.Start(t)
	url := srv.URL
	store := srv.StoreDir

	if _, err := os.Stat(store); err != nil {
		t.Fatalf("store dir should exist while server is running: %v", err)
	}
	srv.Close()

	if _, err := nats.Connect(url, nats.Timeout(300*time.Millisecond), nats.RetryOnFailedConnect(false)); err == nil {
		t.Fatal("expected connect to fail after Close")
	}
	if _, err := os.Stat(store); !os.IsNotExist(err) {
		t.Fatalf("expected store dir %q to be removed, got err=%v", store, err)
	}
}

// TestEmbeddedNATS_RestartKeepsFileStore ensures a Restart preserves the
// filestore so journal/actor restart tests can rely on durability.
func TestEmbeddedNATS_RestartKeepsFileStore(t *testing.T) {
	t.Parallel()

	srv := embeddednats.Start(t)
	store := srv.StoreDir

	nc, _ := nats.Connect(srv.URL)
	js, _ := jetstream.New(nc)
	stream, err := js.CreateStream(t.Context(), jetstream.StreamConfig{
		Name:      "DURABLE",
		Subjects:  []string{"durable.>"},
		Storage:   jetstream.FileStorage,
		Retention: jetstream.LimitsPolicy,
	})
	if err != nil {
		t.Fatalf("create stream: %v", err)
	}
	if _, err := js.Publish(t.Context(), "durable.hello", []byte("hi")); err != nil {
		t.Fatalf("publish: %v", err)
	}
	nc.Close()

	srv.Restart()

	// Store dir path must be preserved.
	if srv.StoreDir != store {
		t.Fatalf("StoreDir changed across restart: %q → %q", store, srv.StoreDir)
	}
	if _, err := os.Stat(filepath.Join(store, "jetstream")); err != nil {
		t.Fatalf("jetstream dir missing after restart: %v", err)
	}

	nc2, err := nats.Connect(srv.URL, nats.Timeout(2*time.Second))
	if err != nil {
		t.Fatalf("connect after restart: %v", err)
	}
	defer nc2.Close()
	js2, _ := jetstream.New(nc2)
	stream2, err := js2.Stream(t.Context(), "DURABLE")
	if err != nil {
		t.Fatalf("stream after restart: %v", err)
	}
	info, err := stream2.Info(t.Context())
	if err != nil {
		t.Fatalf("stream info: %v", err)
	}
	if info.State.Msgs != 1 {
		t.Fatalf("expected 1 message to survive restart, got %d", info.State.Msgs)
	}
	_ = stream
}
