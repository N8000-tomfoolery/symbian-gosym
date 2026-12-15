package property

import (
	"bytes"
	"os"
	"testing"
	"time"

	"gosym/symbian/internal/sys"
)

// These tests need the phone (gosym test --phone); elsewhere they are skipped.
func needPhone(t *testing.T) {
	t.Helper()
	if !sys.Supported {
		t.Skip("needs the phone: gosym test --phone")
	}
}

const testKey = 0x5000 // own category, out of the way of gosym/symbian/metrics (1.., 0xFF, 0x100..)

func TestIntRoundTrip(t *testing.T) {
	needPhone(t)
	cat := Own()
	if err := Define(cat, testKey, Int, true); err != nil {
		t.Fatal(err)
	}
	if err := Define(cat, testKey, Int, true); err != nil {
		t.Fatalf("defining again must not be an error: %v", err)
	}
	if err := SetInt(cat, testKey, -5800); err != nil {
		t.Fatal(err)
	}
	if v, err := GetInt(cat, testKey); err != nil || v != -5800 {
		t.Fatalf("GetInt = %d, %v; want -5800", v, err)
	}
}

func TestBytesRoundTrip(t *testing.T) {
	needPhone(t)
	cat := Own()
	for _, c := range []struct {
		kind Kind
		n    int
	}{{Bytes, 512}, {LargeBytes, 20000}} {
		key := uint32(testKey + 1 + int(c.kind))
		if err := Define(cat, key, c.kind, false); err != nil {
			t.Fatal(err)
		}
		want := bytes.Repeat([]byte("5800"), c.n/4)
		if err := SetBytes(cat, key, want); err != nil {
			t.Fatal(err)
		}
		got, err := GetBytes(cat, key, c.n)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("kind %d: %d bytes back, %v", c.kind, len(got), err)
		}
		if _, err := GetBytes(cat, key, 10); err == nil {
			t.Errorf("kind %d: a too small buffer must fail (KErrOverflow)", c.kind)
		}
	}
}

func TestWatchWakesOnChange(t *testing.T) {
	needPhone(t)
	cat := Own()
	Define(cat, testKey+10, Int, true)
	w, err := Watch(cat, testKey+10)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	go func() {
		time.Sleep(150 * time.Millisecond)
		SetInt(cat, testKey+10, 42)
	}()
	start := time.Now()
	if err := w.Wait(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if d := time.Since(start); d < 100*time.Millisecond || d > 2*time.Second {
		t.Errorf("woke after %v, want about 150 ms", d)
	}
	if v, _ := GetInt(cat, testKey+10); v != 42 {
		t.Errorf("value %d after the wake, want 42", v)
	}
}

func TestWatchDeadline(t *testing.T) {
	needPhone(t)
	cat := Own()
	Define(cat, testKey+11, Int, true)
	w, err := Watch(cat, testKey+11)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	start := time.Now()
	err = w.Wait(time.Now().Add(300 * time.Millisecond))
	if err != os.ErrDeadlineExceeded {
		t.Fatalf("Wait = %v, want os.ErrDeadlineExceeded", err)
	}
	if d := time.Since(start); d < 250*time.Millisecond || d > 2*time.Second {
		t.Errorf("deadline after %v, want about 300 ms", d)
	}
}

func TestOtherCategoryRefused(t *testing.T) {
	needPhone(t)
	// The system category (KUidSystemCategory): defining there needs WriteDeviceData and the right SID.
	if err := Define(0x101F75B6, 0x7FFFFF00, Int, true); err == nil {
		t.Error("defining a property in another program's category must fail")
	}
}
