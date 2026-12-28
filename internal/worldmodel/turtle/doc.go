// Package turtle wraps the chosen Turtle 1.1 parser/serialiser
// (github.com/knakk/rdf, picked in Spike S5, issue #6) behind a small
// surface the rest of internal/worldmodel can use.
//
// The spike's parse/serialise/round-trip tests live in
// internal/worldmodel/turtle_spike_test.go so they exercise both the
// chosen library and the comparison candidate (rdf2go) side-by-side; the
// verdict and rationale are in
// internal/worldmodel/notes/turtle-spike.md.
package turtle
