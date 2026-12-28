package turtle

import (
	"errors"
	"io"
)

// Triple is an RDF triple in an N-Triples-canonical form. Filled in by
// the Spike S5 implementation commit.
type Triple struct {
	S string
	P string
	O string
}

var errNotImplemented = errors.New("turtle: not implemented (Spike S5 scaffold)")

// Parse is the scaffold placeholder — the real implementation lands in
// the next commit.
func Parse(r io.Reader) ([]Triple, error) {
	return nil, errNotImplemented
}

// Serialise is the scaffold placeholder — the real implementation lands
// in the next commit.
func Serialise(w io.Writer, triples []Triple) error {
	return errNotImplemented
}

// Canonicalise is the scaffold placeholder — the real implementation
// lands in the next commit.
func Canonicalise(triples []Triple) []Triple {
	return triples
}
