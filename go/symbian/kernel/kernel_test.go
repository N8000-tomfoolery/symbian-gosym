//go:build !gosym_kernel

package kernel

import "testing"

func TestServeHost(t *testing.T) {
	go Serve(func(r *Request) {
		switch r.Func {
		case 0:
			r.Reply(KErrNone, append([]byte("echo:"), r.In...))
		case 1:
			// no reply: KErrNotSupported
		}
	})
	if got := <-Inject(0, []byte("hi"), 64); got.Result != 0 || string(got.Out) != "echo:hi" {
		t.Fatalf("echo: %+v", got)
	}
	if got := <-Inject(0, []byte("hello"), 4); got.Result != KErrOverflow || string(got.Out) != "echo" {
		t.Fatalf("overflow: %+v", got)
	}
	if got := <-Inject(1, nil, 64); got.Result != KErrNotSupported {
		t.Fatalf("no reply: %+v", got)
	}
}

// The decoder against a record laid out as kglue.cpp's TCrash.
func TestDecodeCrash(t *testing.T) {
	b := make([]byte, crashFixed+len("p[1]0001::Main"))
	le := func(off int, v uint32) {
		b[off], b[off+1], b[off+2], b[off+3] = byte(v), byte(v>>8), byte(v>>16), byte(v>>24)
	}
	le(4, 1)
	le(8, 0x8)
	le(16+15*4, 0x78001234)
	le(84, 0x78000000)
	le(112, 8)
	le(116, 8)
	le(120, 0xdeadbeef)
	copy(b[crashFixed:], "p[1]0001::Main")
	c := decodeCrash(b, 2)
	if c.Exc != 1 || c.Fault != 8 || c.Regs[15] != 0x78001234 || c.CodeBase != 0x78000000 || len(c.Code) != 8 ||
		len(c.Stack) != 2 || c.Stack[0] != 0xdeadbeef || c.Thread != "p[1]0001::Main" || c.Lost != 2 {
		t.Fatalf("%+v", c)
	}
}

func TestCrashBytes(t *testing.T) {
	c := Crash{Thread: "x[2]0001::Main", Exc: 2, Fault: 4, Regs: [17]uint32{15: 0x80001000, 16: 0x30},
		CodeBase: 0x80000000, CodeSize: 0x2000, CodeAt: 0x80000ff8, Code: []byte{1, 2, 3, 4}, Stack: []uint32{7, 8}, Lost: 3}
	d, err := ParseCrash(c.Bytes())
	if err != nil || d.Thread != c.Thread || d.Regs != c.Regs || d.Lost != 3 || len(d.Stack) != 2 || d.Stack[1] != 8 ||
		string(d.Code) != string(c.Code) || d.CodeAt != c.CodeAt {
		t.Fatalf("%+v %v", d, err)
	}
}

func TestParseTrace(t *testing.T) {
	// a thread name record (category 3, sub 4, timestamp + 2 words + "Main") and a thread switch (category 4, sub 6,
	// timestamp + context)
	name := uint32(0x6e69614d) // "Main"
	words := []uint32{
		4<<24 | 3<<16 | TraceTimestampPresent<<8 | (4 + 4 + 8 + 4), 1000, 0xc8001000, 0xc8002000, name,
		6<<24 | 4<<16 | (TraceTimestampPresent|TraceContextPresent)<<8 | 12, 2000, 0xc8001000,
	}
	var got []TraceRecord
	ParseTrace(words, func(r *TraceRecord) { got = append(got, *r) })
	if len(got) != 2 || got[0].Category != 3 || got[0].Sub != 4 || got[0].Time != 1000 || got[0].Data[0] != 0xc8001000 ||
		got[0].String(8) != "Main" || got[1].Category != 4 || got[1].Sub != 6 || got[1].Context != 0xc8001000 || got[1].Time != 2000 {
		t.Fatalf("%+v", got)
	}
}
