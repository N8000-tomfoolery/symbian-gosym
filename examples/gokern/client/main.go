// gokernc: calls each function of the gokern driver (../main.go) and prints the results. Arguments: "panic" ends
// with the panic call, then checks that the driver answers KErrDied; "watch" also starts the driver's kernel event
// watch; "events" only prints the events the driver has seen.
package main

import (
	"fmt"
	"os"
	"time"
)

func main() {
	if r := open("gokern"); r != 0 {
		fmt.Println("open gokern:", r)
		os.Exit(1)
	}
	fmt.Println("gokern open")
	arg := ""
	if len(os.Args) > 1 {
		arg = os.Args[1]
	}
	if arg == "events" { // only the events the driver has seen (after a run with "watch")
		r, out := call(8, nil, 4000)
		fmt.Printf("events: r=%d\n%s", r, out)
		return
	}
	try := func(name string, fn int, in string) int {
		t := time.Now()
		r, out := call(fn, []byte(in), 512)
		if name == "sha256" {
			fmt.Printf("%s: r=%d %x (%d ms)\n", name, r, out, time.Since(t).Milliseconds())
		} else {
			fmt.Printf("%s: r=%d %q (%d ms)\n", name, r, out, time.Since(t).Milliseconds())
		}
		return r
	}
	try("echo", 0, "hello kernel")
	try("sha256", 1, "abc")
	try("info", 2, "")
	try("sleep", 3, "250")
	try("fib", 5, "")
	try("gc", 4, "")
	try("info", 2, "")
	try("unknown", 99, "")
	r, out := call(0, []byte("0123456789"), 4)
	fmt.Printf("overflow: r=%d %q\n", r, out)
	if arg == "watch" {
		try("watch", 7, "")
	}
	if arg == "panic" {
		try("panic", 6, "")
		try("after panic", 0, "x")
	}
	fmt.Println("gokernc done")
}
