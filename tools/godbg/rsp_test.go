package main

import (
	"bufio"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

type fakeTarget struct {
	regs    [17]uint32
	mem     map[uint32]byte
	breaks  map[uint32]int
	stops   []string
	resumed int
	dead    bool
}

func (f *fakeTarget) Regs() ([17]uint32, error)  { return f.regs, nil }
func (f *fakeTarget) SetRegs(r [17]uint32) error { f.regs = r; return nil }
func (f *fakeTarget) ReadMem(a uint32, n int) ([]byte, error) {
	b := make([]byte, n)
	for i := range b {
		b[i] = f.mem[a+uint32(i)]
	}
	return b, nil
}
func (f *fakeTarget) WriteMem(a uint32, b []byte) error {
	for i, c := range b {
		f.mem[a+uint32(i)] = c
	}
	return nil
}
func (f *fakeTarget) SetBreak(a uint32, k int) error { f.breaks[a] = k; return nil }
func (f *fakeTarget) ClearBreak(a uint32) error      { delete(f.breaks, a); return nil }
func (f *fakeTarget) Continue(sig int) error         { f.resumed++; return nil }
func (f *fakeTarget) Poll() (string, bool) {
	if len(f.stops) == 0 {
		return "W00", true
	}
	s := f.stops[0]
	f.stops = f.stops[1:]
	return s, false
}
func (f *fakeTarget) Detach() error              { f.dead = true; return nil }
func (f *fakeTarget) Kill() error                { f.dead = true; return nil }
func (f *fakeTarget) Segments() (uint32, uint32) { return 0x78760000, 0x400000 }

// gdbClient sends packets the way gdb does and returns the replies.
type gdbClient struct {
	t *testing.T
	r *bufio.Reader
	c net.Conn
}

func (g *gdbClient) cmd(p string) string {
	var sum byte
	for i := 0; i < len(p); i++ {
		sum += p[i]
	}
	fmt.Fprintf(g.c, "$%s#%02x", p, sum)
	g.c.SetReadDeadline(time.Now().Add(2 * time.Second))
	for {
		b, err := g.r.ReadByte()
		if err != nil {
			g.t.Fatalf("%s: %v", p, err)
		}
		if b != '$' {
			continue
		}
		s, _ := g.r.ReadString('#')
		g.r.Discard(2)
		return strings.TrimSuffix(s, "#")
	}
}

func TestSession(t *testing.T) {
	f := &fakeTarget{mem: map[uint32]byte{0x1000: 0xaa, 0x1001: 0xbb}, breaks: map[uint32]int{},
		stops: []string{"T05thread:1;"}}
	f.regs[15] = 0x78761234
	a, b := net.Pipe()
	done := make(chan error, 1)
	go func() { done <- NewSession(a, f, "T05thread:1;").Serve() }()
	g := &gdbClient{t: t, r: bufio.NewReader(b), c: b}
	check := func(p, want string) {
		if got := g.cmd(p); got != want {
			t.Errorf("%s: got %q, want %q", p, got, want)
		}
	}
	if got := g.cmd("qSupported:multiprocess+"); !strings.Contains(got, "qXfer:features:read+") {
		t.Fatalf("qSupported: %q", got)
	}
	check("QStartNoAckMode", "OK")
	if got := g.cmd("qXfer:features:read:target.xml:0,fff"); !strings.HasPrefix(got, "l<?xml") {
		t.Fatalf("target.xml: %.40q", got)
	}
	check("?", "T05thread:1;")
	check("qOffsets", "TextSeg=78760000;DataSeg=400000")
	if got := g.cmd("g"); len(got) != 17*8 || got[15*8:16*8] != "34127678" {
		t.Fatalf("g: %q", got)
	}
	check("pf", "34127678")
	check("P0=11223344", "OK")
	if f.regs[0] != 0x44332211 {
		t.Fatalf("P0: %#x", f.regs[0])
	}
	check("m1000,2", "aabb")
	check("M1000,2:0102", "OK")
	check("Z0,78761234,2", "OK")
	if f.breaks[0x78761234] != 2 {
		t.Fatal("Z0 not set")
	}
	check("z0,78761234,2", "OK")
	check("vCont?", "vCont;c;C")
	check("c", "T05thread:1;") // the fake stops once
	check("vCont;c", "W00")    // then the program ends
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if f.resumed != 2 {
		t.Fatalf("resumed %d", f.resumed)
	}
}
