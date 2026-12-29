// Package ids centralises the sources of identifiers and randomness used
// across the module. Production code takes a Source; tests swap in the
// deterministic source from NewDeterministic.
package ids

import (
	cryptorand "crypto/rand"
	"encoding/hex"
	mathrand "math/rand/v2"
	"sync"
)

// Source generates identifiers and random bytes. All non-trivial generators
// (session IDs, turn IDs, correlation IDs, UUID-like tokens) go through a
// Source so tests can fix them.
type Source interface {
	// NewID returns a new identifier. Successive calls return distinct values
	// on a real source; a deterministic source returns a repeatable sequence
	// of 16-byte hex strings.
	NewID() string
	// Read fills p with random bytes and returns len(p), nil. Mirrors
	// crypto/rand.Read's contract.
	Read(p []byte) (int, error)
}

// System returns the production Source, backed by crypto/rand.
func System() Source { return systemSource{} }

type systemSource struct{}

func (systemSource) NewID() string {
	var b [16]byte
	if _, err := cryptorand.Read(b[:]); err != nil {
		panic("ids: crypto/rand.Read failed: " + err.Error())
	}
	return hex.EncodeToString(b[:])
}

func (systemSource) Read(p []byte) (int, error) { return cryptorand.Read(p) }

// NewDeterministic returns a Source whose outputs are determined entirely by
// seed. Two Sources created with the same seed produce the same sequence,
// which lets tests assert exact IDs.
func NewDeterministic(seed int64) Source {
	// Use a PCG RNG seeded with (seed, seed^0x9E3779B97F4A7C15) so flipping
	// one bit of the seed changes both halves of the state.
	r := mathrand.New(mathrand.NewPCG(uint64(seed), uint64(seed)^0x9E3779B97F4A7C15))
	return &deterministicSource{r: r}
}

type deterministicSource struct {
	mu sync.Mutex
	r  *mathrand.Rand
}

func (d *deterministicSource) NewID() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var b [16]byte
	for i := range b {
		b[i] = byte(d.r.Uint32())
	}
	return hex.EncodeToString(b[:])
}

func (d *deterministicSource) Read(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range p {
		p[i] = byte(d.r.Uint32())
	}
	return len(p), nil
}
