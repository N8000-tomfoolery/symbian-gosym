package metrics

import (
	"testing"

	"gosym/symbian/internal/sys"
	"gosym/symbian/property"
)

// Publish and read back through Publish & Subscribe (needs the phone: gosym test --phone).
func TestPublishAndRead(t *testing.T) {
	if !sys.Supported {
		t.Skip("needs the phone: gosym test --phone")
	}
	c := Counter("gosymtest_counter")
	c.Set(5800)
	if err := Publish(); err != nil {
		t.Fatal(err)
	}
	vals, err := Read(property.Own())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, v := range vals {
		got[v.Name] = v.Value
	}
	if got["gosymtest_counter"] != 5800 {
		t.Errorf("gosymtest_counter = %d, want 5800 (all: %v)", got["gosymtest_counter"], got)
	}
	for _, name := range []string{"uptime_s", "heap_alloc", "goroutines", "wakeups"} {
		if _, ok := got[name]; !ok {
			t.Errorf("runtime metric %s missing", name)
		}
	}
	if got["heap_alloc"] <= 0 || got["goroutines"] < 1 {
		t.Errorf("implausible runtime metrics: %v", got)
	}
	if v, err := property.GetInt(property.Own(), 1); err != nil || v < 0 {
		t.Errorf("key 1 (uptime_s) as an int property: %d, %v", v, err)
	}
}
