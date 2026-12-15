package proc

import (
	"encoding/binary"
	"testing"
	"time"
)

func exitRecord(tid, pid, sid uint32, typ, reason int32, cat, name string) []byte {
	r := make([]byte, 300)
	le := binary.LittleEndian
	le.PutUint32(r[0:], tid)
	le.PutUint32(r[4:], pid)
	le.PutUint32(r[8:], sid)
	le.PutUint32(r[12:], uint32(typ))
	le.PutUint32(r[16:], uint32(reason))
	le.PutUint32(r[20:], uint32(len(cat)))
	copy(r[24:], cat)
	le.PutUint32(r[40:], uint32(len(name)))
	copy(r[44:], name)
	return r
}

func TestParseExitPanic(t *testing.T) {
	now := time.Unix(100, 0)
	e := parseExit(exitRecord(7, 3, 0x100058b3, 2, 23, "USER", "Phone[100058b3]0001::Main"), now)
	if e.TID != 7 || e.PID != 3 || e.SID != 0x100058b3 || e.Type != ExitPanic || e.Reason != 23 || e.Category != "USER" {
		t.Fatalf("parsed %+v", e)
	}
	if e.Process() != "Phone[100058b3]0001" || e.Thread() != "Main" || !e.Abnormal() || !e.Time.Equal(now) {
		t.Fatalf("parts %q %q abnormal %v", e.Process(), e.Thread(), e.Abnormal())
	}
	if s := e.String(); s != "Phone[100058b3]0001::Main panic USER 23" {
		t.Fatalf("string %q", s)
	}
}

// A negative reason (kill -11, as qembian's xnthemeserver) must stay negative, and count as abnormal.
func TestParseExitKillNegativeReason(t *testing.T) {
	e := parseExit(exitRecord(1, 2, 3, 0, -11, "Kill", "x[1]0001::y"), time.Time{})
	if e.Type != ExitKill || e.Reason != -11 || !e.Abnormal() {
		t.Fatalf("parsed %+v", e)
	}
	if s := e.String(); s != "x[1]0001::y kill -11 (Kill)" {
		t.Fatalf("string %q", s)
	}
}

func TestParseExitNormalEnd(t *testing.T) {
	e := parseExit(exitRecord(1, 2, 3, 0, 0, "Kill", "a::b"), time.Time{})
	if e.Abnormal() || e.String() != "a::b ended" {
		t.Fatalf("normal end: %+v %q", e, e.String())
	}
}

// Lengths outside the record (a corrupt or short record) give empty strings, not a panic.
func TestParseExitBadLengths(t *testing.T) {
	r := exitRecord(1, 2, 3, 2, 0, "", "")
	binary.LittleEndian.PutUint32(r[20:], 99)
	binary.LittleEndian.PutUint32(r[40:], 1000)
	e := parseExit(r, time.Time{})
	if e.Category != "" || e.Name != "" || e.Process() != "" {
		t.Fatalf("bad lengths: %+v", e)
	}
}

func TestWatchExitsOffPhone(t *testing.T) {
	if _, err := WatchExits(); err == nil {
		t.Skip("on a phone")
	}
}
