// Package clock is the only place in the module that reads the real wall
// clock. Every other package takes a Clock interface; tests swap in a fake.
// A CI lint rejects direct time.Now/time.Sleep use outside this package.
package clock
