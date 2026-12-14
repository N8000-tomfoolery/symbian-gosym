// gowasm: the gosym test program. It checks the runtime parts a Go program needs on the 5800:
// goroutines and channels, maps, fmt, sleeping, the clocks, arguments, crypto/rand (TRandom) and sha256,
// and the gosym/symbian package. Build and run: ./gosym run examples/gowasm [-- ARGS].
package main

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"os"
	"time"

	"gosym/symbian"
)

func fib(n int) int {
	if n < 2 {
		return n
	}
	return fib(n-1) + fib(n-2)
}

func main() {
	ch := make(chan int)
	for i := 0; i < 4; i++ {
		go func(i int) { ch <- fib(20 + i) }(i)
	}
	s := 0
	for i := 0; i < 4; i++ {
		s += <-ch
	}
	m := map[string]int{"5800": 5800}
	fmt.Printf("hello from Go on wasm: sum=%d map=%v\n", s, m)

	fmt.Printf("args: %q\n", os.Args)
	fmt.Printf("time: %s (year ok: %v)\n", time.Now().UTC().Format(time.RFC3339), time.Now().Year() >= 2024)

	t0, k0 := time.Now(), symbian.Ticks()
	time.Sleep(250 * time.Millisecond)
	fmt.Printf("sleep 250ms: %v by time.Since, %d ms by symbian.Ticks\n",
		time.Since(t0).Round(time.Millisecond), symbian.Ticks()-k0)

	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		fmt.Println("crypto/rand:", err)
	}
	fmt.Printf("random: %x\n", b)
	fmt.Printf("sha256(\"5800\"): %x\n", sha256.Sum256([]byte("5800")))

	if _, err := os.ReadFile("E:/no-such-file.txt"); err != nil {
		fmt.Println("missing file:", err)
	}
	// File round trip (works with compiler = "tinygo-native"; the wasm backends have no files yet).
	const path = "E:/gosym-test.txt"
	if err := os.WriteFile(path, []byte("hello 5800\n"), 0o644); err != nil {
		fmt.Println("files:", err)
	} else {
		st, err1 := os.Stat(path)
		data, err2 := os.ReadFile(path)
		err3 := os.Remove(path)
		size := int64(-1)
		if st != nil {
			size = st.Size()
		}
		fmt.Printf("files: size=%d read=%q errs=%v %v %v\n", size, data, err1, err2, err3)
	}
	symbian.Log("gowasm done")
	fmt.Println("done, on phone:", symbian.OnPhone)
}
