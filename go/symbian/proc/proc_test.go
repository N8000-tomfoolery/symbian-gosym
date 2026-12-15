package proc

import (
	"testing"

	"gosym/symbian/internal/sys"
)

func TestListHasSelf(t *testing.T) {
	if !sys.Supported {
		t.Skip("needs the phone: gosym test --phone")
	}
	list, err := List()
	if err != nil {
		t.Fatal(err)
	}
	self := 0
	for _, p := range list {
		if p.Self {
			self++
			if p.SID != sys.OwnSID() || p.PID == 0 || p.Name == "" || p.Threads < 1 {
				t.Errorf("own entry is implausible: %+v (own SID %#x)", p, sys.OwnSID())
			}
		}
	}
	if self != 1 {
		t.Errorf("%d entries with Self, want 1 (list: %+v)", self, list)
	}
}
