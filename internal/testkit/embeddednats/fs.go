package embeddednats

import "os"

// removeAll is a thin wrapper used so tests can swap it out if needed.
// Mostly it exists to make the control flow in Close() readable.
func removeAll(path string) error { return os.RemoveAll(path) }
