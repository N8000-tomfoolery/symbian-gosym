package metrics

import "testing"

func TestParse(t *testing.T) {
	got, err := parse([]byte(`{"uptime_s":12,"heap_alloc":4096,"a \"b\"":-3, "x" : 0 }`))
	if err != nil {
		t.Fatal(err)
	}
	want := []Value{{"uptime_s", 12}, {"heap_alloc", 4096}, {`a "b"`, -3}, {"x", 0}}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %v, want %v", i, got[i], want[i])
		}
	}
	for _, bad := range []string{``, `{`, `{"a"}`, `{"a":}`, `{"a":1`, `[1]`, `{"a`} {
		if _, err := parse([]byte(bad)); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
	if v, err := parse([]byte(`{}`)); err != nil || len(v) != 0 {
		t.Errorf("{}: %v %v", v, err)
	}
}

// Outside a native build no program publishes: Read reports ErrNone.
func TestReadNone(t *testing.T) {
	if _, err := Read(0x12345678); err != ErrNone {
		t.Errorf("Read on the PC: %v, want ErrNone", err)
	}
}
