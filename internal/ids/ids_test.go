package ids_test

import (
	"bytes"
	"testing"

	"github.com/mikedewar/agent/internal/ids"
)

// TestIDs_DeterministicSourceRepeatable asserts that two deterministic
// sources created from the same seed produce byte-for-byte identical
// outputs — both for NewID() and for Read() — across process runs.
func TestIDs_DeterministicSourceRepeatable(t *testing.T) {
	t.Parallel()

	a := ids.NewDeterministic(42)
	b := ids.NewDeterministic(42)
	if a == nil || b == nil {
		t.Fatal("NewDeterministic returned nil")
	}

	for i := 0; i < 16; i++ {
		ga, gb := a.NewID(), b.NewID()
		if ga == "" {
			t.Fatalf("NewID[%d] empty", i)
		}
		if ga != gb {
			t.Fatalf("NewID[%d] diverged: %q vs %q", i, ga, gb)
		}
	}

	bufA := make([]byte, 64)
	bufB := make([]byte, 64)
	if _, err := a.Read(bufA); err != nil {
		t.Fatalf("Read(a): %v", err)
	}
	if _, err := b.Read(bufB); err != nil {
		t.Fatalf("Read(b): %v", err)
	}
	if !bytes.Equal(bufA, bufB) {
		t.Fatalf("Read diverged: %x vs %x", bufA, bufB)
	}

	// Different seed → different sequence.
	c := ids.NewDeterministic(43)
	if c.NewID() == ids.NewDeterministic(42).NewID() {
		t.Fatal("different seeds produced identical first NewID")
	}
}
