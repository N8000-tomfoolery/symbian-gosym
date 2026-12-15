package sound

import (
	"encoding/binary"
	"testing"
)

func TestPCM16WAVHeader(t *testing.T) {
	b := PCM16WAV(8000, []int16{0, 1000, -1000, 32767})
	if len(b) != 44+8 || string(b[0:4]) != "RIFF" || string(b[8:16]) != "WAVEfmt " || string(b[36:40]) != "data" {
		t.Fatalf("header %q", b[:44])
	}
	le := binary.LittleEndian
	if le.Uint32(b[4:]) != 36+8 || le.Uint16(b[20:]) != 1 || le.Uint16(b[22:]) != 1 || le.Uint32(b[24:]) != 8000 ||
		le.Uint32(b[28:]) != 16000 || le.Uint16(b[32:]) != 2 || le.Uint16(b[34:]) != 16 || le.Uint32(b[40:]) != 8 {
		t.Fatalf("fields % x", b[:44])
	}
	if int16(le.Uint16(b[46:])) != 1000 || int16(le.Uint16(b[48:])) != -1000 || int16(le.Uint16(b[50:])) != 32767 {
		t.Fatalf("samples % x", b[44:])
	}
}

func TestNotSupportedOnPC(t *testing.T) {
	if err := Tone(440, 0, 0, nil); err == nil {
		t.Skip("running on a phone")
	}
	if Playing() {
		t.Fatal("playing on the PC")
	}
}
