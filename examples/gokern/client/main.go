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
	arg := ""
	if len(os.Args) > 1 {
		arg = os.Args[1]
	}
	if arg == "bootlog" { // the boot timeline of the gobootlog kernel extension (../../gobootlog)
		bootlog()
		return
	}
	if r := open("gokern"); r != 0 {
		fmt.Println("open gokern:", r)
		os.Exit(1)
	}
	fmt.Println("gokern open")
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
	if arg == "hooks" { // kernel memory, ROM patching, the HAL group
		hooks()
		return
	}
	if arg == "watch" {
		try("watch", 7, "")
	}
	if arg == "panic" {
		try("panic", 6, "")
		try("after panic", 0, "x")
	}
	fmt.Println("gokernc done")
}

func le(v uint32) []byte { return []byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24)} }

// hooks checks the driver's kernel hooks: info with this program's capabilities, kernel.Read against a user-side read
// of the ROM, the HAL group, and a ROM patch that this program sees in its own address space.
func hooks() {
	r, out := call(2, nil, 512)
	fmt.Printf("info: r=%d %s\n", r, out)
	rom := romHeader()
	r, out = call(9, append(le(rom), le(16)...), 64)
	fmt.Printf("read ROM header %#x: r=%d kernel %x, user %x\n", rom, r, out, peek(rom, 16))
	r, out = call(9, append(le(4), le(16)...), 64)
	fmt.Printf("read unmapped 0x4: r=%d\n", r)
	r, out = hal(28, 0, []byte("hello hal"), 64)
	fmt.Printf("hal 28/0: r=%d %q\n", r, out)
	r, out = hal(28, 1, nil, 128)
	fmt.Printf("hal 28/1: r=%d %q\n", r, out)
	addr := rom + 0x180
	fmt.Printf("ROM %#x before: %q\n", addr, peek(addr, 16))
	r, _ = call(10, append(le(addr), []byte("gosym was here!!")...), 0)
	fmt.Printf("patch: r=%d, user side now: %q\n", r, peek(addr, 16))
	r, _ = call(10, append(le(addr), []byte("again")...), 0)
	fmt.Printf("patch over non-zero bytes: r=%d (KErrNotFound -1 expected)\n", r)
	r, _ = call(12, nil, 0)
	fmt.Printf("function 12 (Require TCB): r=%d (KErrPermissionDenied -46 expected)\n", r)
	r, _ = call(11, le(addr), 0)
	fmt.Printf("restore: r=%d, user side now: %q\n", r, peek(addr, 16))
}

func bootlog() {
	if r := open("gobootlog"); r != 0 {
		fmt.Println("open gobootlog:", r)
		os.Exit(1)
	}
	r, out := call(1, nil, 1000)
	fmt.Printf("bootlog summary: r=%d %s\n", r, out)
	r, out = call(0, nil, 60000)
	fmt.Printf("bootlog timeline: r=%d, %d bytes\n%s", r, len(out), out)
}
