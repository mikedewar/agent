// Command faultpoint is a tiny helper the crash tests build and run. It
// prints "pre-boom", calls crash.Point("boom"), then prints "post-boom".
// Under the crashtest build tag with FAULT_POINT=boom, the Point call
// aborts the process before the second line prints.
package main

import (
	"fmt"
	"os"

	"github.com/mikedewar/agent/internal/testkit/crash"
)

func main() {
	fmt.Println("pre-boom")
	// Arm from env so the same binary can be re-run with and without a fault.
	if name := os.Getenv("FAULT_POINT"); name != "" {
		crash.SetArmed(name)
	}
	crash.Point("boom")
	fmt.Println("post-boom")
}
