// Package embeddednats starts an in-process nats-server with JetStream for
// tests. Every server picks a random free port and a fresh file store under
// t.TempDir(), and shuts down automatically via t.Cleanup. Restart() tears
// the process down and brings it back up pointing at the same store so
// durability-dependent tests can prove replay works.
package embeddednats

import (
	"path/filepath"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
)

// Server is a running embedded nats-server pinned to a test.
type Server struct {
	// URL is the client URL (nats://host:port).
	URL string
	// StoreDir is the JetStream file-store root. It is removed by t.Cleanup
	// unless a test explicitly keeps it. Restart() leaves it in place.
	StoreDir string

	tb      testing.TB
	srv     *natsserver.Server
	opts    *natsserver.Options
	stopped bool
}

// Start spins up a fresh server. The caller never needs to call Close or
// Restart in the happy path — t.Cleanup handles teardown.
func Start(tb testing.TB) *Server {
	tb.Helper()
	store := tb.TempDir()
	s := &Server{
		tb:       tb,
		StoreDir: store,
		opts: &natsserver.Options{
			Host:                  "127.0.0.1",
			Port:                  -1, // random free port
			JetStream:             true,
			StoreDir:              store,
			NoLog:                 true,
			NoSigs:                true,
			MaxControlLine:        2048,
			DisableShortFirstPing: true,
		},
	}
	s.spawn()
	tb.Cleanup(s.Close)
	return s
}

// Close stops the server and removes the store dir. Safe to call more than
// once; subsequent calls are no-ops.
func (s *Server) Close() {
	s.tb.Helper()
	if s.stopped {
		return
	}
	s.stopped = true
	if s.srv != nil {
		s.srv.Shutdown()
		s.srv.WaitForShutdown()
		s.srv = nil
	}
	// Remove the store dir explicitly — t.TempDir() will do this too, but
	// tests assert on its disappearance right after Close.
	_ = removeAll(s.StoreDir)
}

// Restart stops the running server and starts a new one pointing at the same
// store dir. It's used by the file-store durability test.
func (s *Server) Restart() {
	s.tb.Helper()
	if s.srv != nil {
		s.srv.Shutdown()
		s.srv.WaitForShutdown()
		s.srv = nil
	}
	s.spawn()
}

func (s *Server) spawn() {
	s.tb.Helper()
	srv, err := natsserver.NewServer(s.opts)
	if err != nil {
		s.tb.Fatalf("embeddednats: NewServer: %v", err)
	}
	go srv.Start()
	if !srv.ReadyForConnections(5 * time.Second) {
		srv.Shutdown()
		s.tb.Fatal("embeddednats: server not ready within 5s")
	}
	s.srv = srv
	s.URL = srv.ClientURL()
	// Normalise store dir to its absolute form so cross-platform path
	// comparisons work.
	s.StoreDir, _ = filepath.Abs(s.opts.StoreDir)
}
