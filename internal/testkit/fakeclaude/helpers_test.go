package fakeclaude_test

import (
	"os"
)

// pathEnv is the PATH inherited by the fakeclaude child so it can find any
// binaries the scenario may trigger. Tests never rely on this for the fake
// itself; they invoke it by absolute path.
func pathEnv() string { return os.Getenv("PATH") }

func writeAll(path string, data []byte) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
