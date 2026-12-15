package connmon

import (
	"testing"
	"time"
)

func TestEventStrings(t *testing.T) {
	cases := []struct {
		e    Event
		want string
	}{
		{Event{Type: CreateConnection, Conn: 3}, "connection 3 created"},
		{Event{Type: DeleteConnection, Conn: 3, Down: 10, Up: 20, Value: 1}, "connection 3 deleted (down 10, up 20 bytes)"},
		{Event{Type: ConnectionStatusChange, Conn: 3, Value: 7000}, "connection 3 status 7000 (link layer open)"},
		{Event{Type: ConnectionStatusChange, Conn: 3, Sub: 1, Value: 8150}, "connection 3 sub 1 status 8150 (config daemon)"},
		{Event{Type: NetworkRegistrationChange, Value: 6}, "network registration home network"},
		{Event{Type: NetworkStatusChange, Value: 2}, "network status attached"},
		{Event{Type: BearerChange, Conn: 4, Value: 7}, "connection 4 bearer EDGE"},
		{Event{Type: SignalStrengthChange, Value: -85}, "signal -85 dBm"},
		{Event{Type: PacketDataUnavailable}, "packet data unavailable"},
		{Event{Type: 99, Value: 5}, "event 99 5"},
	}
	for _, c := range cases {
		if got := c.e.String(); got != c.want {
			t.Errorf("%+v: %q, want %q", c.e, got, c.want)
		}
	}
}

func TestEnumNamesOutOfRange(t *testing.T) {
	if Registration(42).String() != "registration 42" || Registration(-1).String() != "registration -1" {
		t.Fatal("registration out of range")
	}
	if BearerInfo(99).String() != "bearer info 99" || Bearer(99).String() != "bearer 99" {
		t.Fatal("bearer out of range")
	}
	if NetworkStatus(9).String() != "network status 9" {
		t.Fatal("network status out of range")
	}
}

func TestPacketBearers(t *testing.T) {
	for _, b := range []Bearer{2, 5, 7, 31, 34, 36} {
		if !b.Packet() {
			t.Errorf("%s should be packet data", b)
		}
	}
	for _, b := range []Bearer{1, 3, 8, 9} {
		if b.Packet() {
			t.Errorf("%s should not be packet data", b)
		}
	}
}

func TestSymbianTime(t *testing.T) {
	// Symbian's Unix epoch constant is 1970-01-01.
	if got := SymbianTime(0x00dcddb30f2f8000); !got.Equal(time.Unix(0, 0)) {
		t.Fatalf("epoch: got %v", got)
	}
	// Regression (S24, 2026-12-15): a connection started that day read as 2027-12-28 with a 0001-01-01 base.
	want := time.Date(2026, 12, 15, 18, 29, 16, 0, time.UTC)
	if got := SymbianTime(want.UnixMicro() + 0x00dcddb30f2f8000); !got.Equal(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestOpenOffPhone(t *testing.T) {
	if _, err := Open(); err == nil {
		t.Skip("on a phone")
	}
}
