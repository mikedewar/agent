//go:build crashtest

package crash

import (
	"os"
	"sync/atomic"
)

// armed holds the name set by SetArmed. An empty string means no point is
// armed. Stored as *string via atomic.Value so reads from Point are cheap.
var armed atomic.Value // *string

// Point is called at an injection site. Under the `crashtest` tag, if
// SetArmed has been called with the same name, this aborts the process via
// os.Exit(139) — the conventional "crashed" exit. The exit code is well
// outside the 0-125 range that Go test binaries use for normal failures.
func Point(name string) {
	v, _ := armed.Load().(*string)
	if v == nil || *v != name {
		return
	}
	os.Exit(139)
}

// SetArmed arms the registry to kill when Point(name) is reached.
func SetArmed(name string) {
	v := name
	armed.Store(&v)
}
