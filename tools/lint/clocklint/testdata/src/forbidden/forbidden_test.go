package forbidden

import (
	"testing"
	"time"
)

// Direct time.Now calls inside _test.go files are exempt — they exercise
// the analyzer's test-file filter. No //want annotation.
func TestOK(t *testing.T) {
	_ = time.Now()
	time.Sleep(time.Nanosecond)
}
