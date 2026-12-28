// Package router decides which session an inbound message belongs to. It
// applies deterministic rules (including the pin header) first and falls
// back to a structured Claude call that returns route | create | clarify.
package router
