//go:build !crashtest

package crash

// Point is called at an injection site in production code. In the default
// build (no `crashtest` tag) this is a no-op and costs nothing beyond the
// function call frame.
func Point(name string) { _ = name }

// SetArmed arms the registry to kill when Point(name) is reached. In the
// default build this is a no-op — nothing can fire.
func SetArmed(name string) { _ = name }
