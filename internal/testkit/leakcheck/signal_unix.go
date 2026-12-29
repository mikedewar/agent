//go:build unix

package leakcheck

import "syscall"

// syscallSignalZero probes process liveness on unix without delivering a
// real signal.
var syscallSignalZero = syscall.Signal(0)
