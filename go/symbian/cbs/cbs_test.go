package cbs

import (
	"encoding/hex"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

// pack7 packs septets as TS 23.038 6.1.2.1.1 (the test's own encoder).
func pack7(s []byte) []byte {
	var out []byte
	var acc uint32
	bits := 0
	for _, x := range s {
		acc |= uint32(x&0x7F) << bits
		bits += 7
		for bits >= 8 {
			out = append(out, byte(acc))
			acc >>= 8
			bits -= 8
		}
	}
	if bits > 0 {
		out = append(out, byte(acc))
	}
	return out
}

func septets(t *testing.T, text string) []byte {
	var s []byte
	for _, r := range text {
		i := strings.IndexRune(gsm7Basic, r)
		if i >= 0 {
			s = append(s, byte(len([]rune(gsm7Basic[:i]))))
			continue
		}
		found := false
		for k, v := range gsm7Ext {
			if v == r {
				s = append(s, 0x1B, k)
				found = true
			}
		}
		if !found {
			t.Fatalf("no GSM 7-bit character for %q", r)
		}
	}
	return s
}

// gsmPage builds an 88-byte page with GSM 7-bit content padded with CR.
func gsmPage(t *testing.T, serial, id uint16, dcs byte, n, total int, text string) []byte {
	s := septets(t, text)
	for len(s) < 93 {
		s = append(s, 0x0D)
	}
	c := pack7(s)[:ContentSize]
	return append([]byte{byte(serial >> 8), byte(serial), byte(id >> 8), byte(id), dcs, byte(n<<4 | total)}, c...)
}

func mustPage(t *testing.T, b []byte) Page {
	p, err := ParsePage(b)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// The page that qembian's vnet.py sent to the 5800 in the 2026-12-15 test (topic 1000, "Hello from the lab").
const vnetPage = "c00003e80f11c8329bfd0699e5ef36888e2e83d86171a3d168341a8d46a3d168341a8d46a3d168341a8d46a3d168341a8d46a3d168341a8d46a3d168341a8d46a3d168341a8d46a3d168341a8d46a3d168341a8d46a3d100"

func TestParseVnetPage(t *testing.T) {
	b, _ := hex.DecodeString(vnetPage)
	p := mustPage(t, b)
	if p.Serial != 0xC000 || p.ID != 1000 || p.DCS != 0x0F || p.Number != 1 || p.Total != 1 {
		t.Fatalf("header %+v", p)
	}
	if p.Scope() != ScopeCell || p.Code() != 0 || p.Update() != 0 {
		t.Fatalf("serial parts %d %d %d", p.Scope(), p.Code(), p.Update())
	}
	text, lang := Decode(p.DCS, [][ContentSize]byte{p.Content})
	if text != "Hello from the lab" || lang != "" {
		t.Fatalf("text %q lang %q", text, lang)
	}
}

func TestShortPageRefused(t *testing.T) {
	if _, err := ParsePage(make([]byte, 87)); err != ErrShortPage {
		t.Fatal(err)
	}
}

func TestPageParameterZeroIsOneOfOne(t *testing.T) {
	b := gsmPage(t, 1, 2, 0x0F, 1, 1, "x")
	b[5] = 0x00
	if p := mustPage(t, b); p.Number != 1 || p.Total != 1 {
		t.Fatalf("%d/%d", p.Number, p.Total)
	}
	b[5] = 0x32 // page 3 of 2: invalid, also read as 1/1
	if p := mustPage(t, b); p.Number != 1 || p.Total != 1 {
		t.Fatalf("%d/%d", p.Number, p.Total)
	}
}

func TestGSM7ExtensionTableAndFullPage(t *testing.T) {
	text := "Prijs 5€ [test] {a|b} ~^\\"
	p := mustPage(t, gsmPage(t, 1, 919, 0x05, 1, 1, text))
	got, lang := Decode(p.DCS, [][ContentSize]byte{p.Content})
	if got != text || lang != "nl" {
		t.Fatalf("%q %q", got, lang)
	}
	full := strings.Repeat("a", 93)
	p = mustPage(t, gsmPage(t, 1, 1, 0x0F, 1, 1, full))
	if got, _ := Decode(p.DCS, [][ContentSize]byte{p.Content}); got != full {
		t.Fatalf("93 characters: %q", got)
	}
}

func TestLanguageIndicationGSM7(t *testing.T) {
	p := mustPage(t, gsmPage(t, 1, 919, 0x10, 1, 1, "NL\rBrand in de buurt"))
	got, lang := Decode(p.DCS, [][ContentSize]byte{p.Content})
	if got != "Brand in de buurt" || lang != "nl" {
		t.Fatalf("%q %q", got, lang)
	}
}

func ucs2Content(prefix []byte, text string) [ContentSize]byte {
	var c [ContentSize]byte
	b := append([]byte{}, prefix...)
	for _, u := range utf16.Encode([]rune(text)) {
		b = append(b, byte(u>>8), byte(u))
	}
	copy(c[:], b)
	return c
}

func TestUCS2AndLanguageIndication(t *testing.T) {
	if got, lang := Decode(0x48, [][ContentSize]byte{ucs2Content(nil, "Gevaar € ☢")}); got != "Gevaar € ☢" || lang != "" {
		t.Fatalf("%q %q", got, lang)
	}
	// DCS 0x11: 2 packed GSM 7-bit characters ("en"), then UCS-2
	if got, lang := Decode(0x11, [][ContentSize]byte{ucs2Content(pack7([]byte{'e', 'n'}), "Alert")}); got != "Alert" || lang != "en" {
		t.Fatalf("%q %q", got, lang)
	}
}

func TestEightBit(t *testing.T) {
	var c [ContentSize]byte
	copy(c[:], "caf\xe9")
	if got, _ := Decode(0x44, [][ContentSize]byte{c}); got != "café" {
		t.Fatalf("%q", got)
	}
}

func TestCodingTable(t *testing.T) {
	cases := []struct {
		dcs  byte
		a    alphabet
		lang string
	}{{0x00, alphaGSM7, "de"}, {0x05, alphaGSM7, "nl"}, {0x0F, alphaGSM7, ""}, {0x21, alphaGSM7, "he"},
		{0x48, alphaUCS2, ""}, {0x44, alpha8bit, ""}, {0x40, alphaGSM7, ""}, {0x96, alpha8bit, ""},
		{0xF0, alphaGSM7, ""}, {0xF4, alpha8bit, ""}, {0x30, alphaGSM7, ""}}
	for _, c := range cases {
		if a, l, _ := coding(c.dcs); a != c.a || l != c.lang {
			t.Errorf("DCS %02x: %v %q", c.dcs, a, l)
		}
	}
}

func TestJoinerTwoPagesOutOfOrderAndRepeats(t *testing.T) {
	now := time.Unix(1000, 0)
	var j Joiner
	p1 := mustPage(t, gsmPage(t, 0x3010, 4371, 0x0F, 1, 2, strings.Repeat("a", 93)))
	p2 := mustPage(t, gsmPage(t, 0x3010, 4371, 0x0F, 2, 2, "END"))
	if _, ok := j.Add(p2, now); ok {
		t.Fatal("message after page 2 of 2 alone")
	}
	m, ok := j.Add(p1, now)
	if !ok || m.Text != strings.Repeat("a", 93)+"END" || m.Pages != 2 || m.ID != 4371 || !m.Warning() {
		t.Fatalf("%v %+v", ok, m)
	}
	// the repetition of both pages is dropped
	if _, ok := j.Add(p1, now.Add(time.Minute)); ok {
		t.Fatal("repeat passed")
	}
	if _, ok := j.Add(p2, now.Add(time.Minute)); ok {
		t.Fatal("repeat passed")
	}
	// a new update number is a new message
	p3 := mustPage(t, gsmPage(t, 0x3011, 4371, 0x0F, 1, 1, "Update"))
	if m, ok := j.Add(p3, now); !ok || m.Text != "Update" || m.Update() != 1 {
		t.Fatalf("%v %+v", ok, m)
	}
	// after Keep the same message passes again; Forget does it at once
	if _, ok := j.Add(p3, now.Add(25*time.Hour)); !ok {
		t.Fatal("not passed after Keep")
	}
	j.Forget(4371, 0x3011)
	if _, ok := j.Add(p3, now.Add(25*time.Hour)); !ok {
		t.Fatal("not passed after Forget")
	}
}

func TestJoinerTopicsAndStaleParts(t *testing.T) {
	now := time.Unix(1000, 0)
	j := Joiner{Topics: map[uint16]bool{919: true}}
	if _, ok := j.Add(mustPage(t, gsmPage(t, 1, 100, 0x0F, 1, 1, "x")), now); ok {
		t.Fatal("other topic passed")
	}
	p1 := mustPage(t, gsmPage(t, 2, 919, 0x0F, 1, 2, "first"))
	p2 := mustPage(t, gsmPage(t, 2, 919, 0x0F, 2, 2, "second"))
	j.Add(p1, now)
	if _, ok := j.Add(p2, now.Add(31*time.Minute)); ok {
		t.Fatal("joined with a page older than MaxAge")
	}
	if m, ok := j.Add(p1, now.Add(32*time.Minute)); !ok || m.Text != "firstsecond" {
		t.Fatalf("%v %q", ok, m.Text)
	}
}

func TestJoinerDropsWCDMA(t *testing.T) {
	var j Joiner
	if _, ok := j.Add(Page{Format: FormatWCDMA, Number: 1, Total: 1}, time.Now()); ok {
		t.Fatal("WCDMA page passed")
	}
}

func TestReceiverNotSupportedOnPC(t *testing.T) {
	if _, err := Open(Options{}); err == nil {
		t.Skip("running on a phone")
	}
}

func TestIsWarning(t *testing.T) {
	for id, w := range map[uint16]bool{919: false, 4351: false, 4352: true, 4371: true, 6399: true, 6400: false} {
		if IsWarning(id) != w {
			t.Errorf("%d", id)
		}
	}
}
