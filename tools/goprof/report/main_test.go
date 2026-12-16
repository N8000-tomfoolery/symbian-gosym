package main

import (
	"strings"
	"testing"
)

const testProfile = `goprof 1
period 1 1000
seconds 1.00
samples 10 taken 10 dropped 0
modes 10=8 13=2
seg 78720000 1000 C:\sys\bin\app.exe
thread c8001000 app.exe[e5800a00]0001::gosym
thread c8002000 ekern.exe[100041af]0001::Null
s 78720010 c8001000 6
s 78720ff0 c8001000 2
s 8005e010 c8002000 2
rom 8005df88 3dea0 sys\bin\ekern.exe
`

func TestReport(t *testing.T) {
	p, err := parse(strings.NewReader(testProfile))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.segs) != 2 || len(p.threads) != 2 || len(p.samples) != 3 {
		t.Fatalf("parsed %d segs, %d threads, %d samples", len(p.segs), len(p.threads), len(p.samples))
	}
	if s := p.seg(0x78720ff0); s == nil || s.name != `C:\sys\bin\app.exe` {
		t.Fatalf("seg of 0x78720ff0: %+v", s)
	}
	if s := p.seg(0x78721000); s != nil {
		t.Fatalf("seg after the end: %+v", s)
	}
	if w := p.where(0x8005e010, 256); w != "ekern.exe+0x0" {
		t.Fatalf("where: %q", w)
	}
	// symbols: the segment's base is the ELF's .text address
	p.segs[0].syms = &symtab{text: 0x8000, addrs: []uint64{0x8000, 0x8f00}, ends: []uint64{0x8100, 0x9000},
		names: []string{"main.work", "main.main"}}
	if w := p.where(0x78720010, 256); w != "main.work (app.exe)" {
		t.Fatalf("where with symbols: %q", w)
	}
	r := report(p, "gosym", 5, 256)
	if !strings.Contains(r, "8 samples of threads") || !strings.Contains(r, " 75.00%  main.work (app.exe)") ||
		!strings.Contains(r, " 25.00%  main.main (app.exe)") || strings.Contains(r, "ekern") {
		t.Fatalf("report:\n%s", r)
	}
	if _, err := parse(strings.NewReader("hello\n")); err == nil {
		t.Fatal("parse accepted a non-profile")
	}
}
