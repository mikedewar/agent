// Package ids centralises the sources of identifiers and randomness used
// across the module. Production code takes a Source; tests swap in the
// deterministic source from NewDeterministic.
//
// Scaffold only — behaviour arrives in the implementation commit for #55.
package ids

// Source generates identifiers and random bytes. All non-trivial generators
// (session IDs, turn IDs, correlation IDs, UUID-like tokens) go through a
// Source so tests can fix them.
type Source interface {
	// NewID returns a new identifier. Successive calls return distinct values
	// on a real source; a deterministic source returns a repeatable sequence.
	NewID() string
	// Read fills p with random bytes and returns len(p), nil. Mirrors
	// crypto/rand.Read's contract.
	Read(p []byte) (int, error)
}

// System returns the production Source, backed by crypto/rand.
// Scaffold only.
func System() Source { return nil }

// NewDeterministic returns a Source whose outputs are determined entirely by
// seed. Two Sources created with the same seed produce the same sequence,
// which lets tests assert exact IDs.
// Scaffold only.
func NewDeterministic(_ int64) Source { return nil }
