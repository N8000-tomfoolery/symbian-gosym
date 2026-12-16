package main

import (
	"strings"
	"testing"

	"gosym/symbian/kernel"
)

// The handler on the PC (kernel_other.go): no kernel involved.
func TestHandle(t *testing.T) {
	go kernel.Serve(handle)
	if g := <-kernel.Inject(fnEcho, []byte("go"), 16); string(g.Out) != "GO" {
		t.Fatalf("echo: %+v", g)
	}
	if g := <-kernel.Inject(fnSHA256, []byte("abc"), 64); len(g.Out) != 32 || g.Out[0] != 0xba {
		t.Fatalf("sha256: %x", g.Out)
	}
	if g := <-kernel.Inject(fnFib, nil, 256); string(g.Out) != "map[20:6765 21:10946 22:17711 23:28657]" {
		t.Fatalf("fib: %s", g.Out)
	}
	if g := <-kernel.Inject(fnGC, nil, 256); !strings.HasPrefix(string(g.Out), "gc: ") {
		t.Fatalf("gc: %s", g.Out)
	}
}
