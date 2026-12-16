// gdbtest: the program godbg's test debugs. gdb sets a breakpoint in work, reads n and counter, changes counter.
package main

import (
	"fmt"
	"time"

	_ "gosym/symbian"
)

var counter int

//go:noinline
func work(n int) int {
	counter++
	return (n*3 + 1) % 1000003
}

func main() {
	n := 1
	for i := 0; i < 200; i++ {
		n = work(n)
		fmt.Printf("gdbtest: i=%d n=%d counter=%d\n", i, n, counter)
		time.Sleep(300 * time.Millisecond)
	}
}
