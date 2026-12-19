// golchanc: runs the tests of the golchan driver (../main.go) and prints one line per test, then the failures.
package main

import (
	"fmt"
	"os"
)

func main() {
	fails, out := run()
	fmt.Print(out)
	fmt.Printf("golchan tests: %d failures\n", fails)
	if fails != 0 {
		os.Exit(1)
	}
}
