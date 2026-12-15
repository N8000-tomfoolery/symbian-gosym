// Package cbs receives cell broadcast messages (3GPP TS 23.041): short texts that the network sends to every phone
// in a cell, on a 16-bit message identifier (the "topic" or "channel"). Public warning systems (EU-Alert, NL-Alert,
// CMAS) use cell broadcast too.
//
// The receiver (Open) reads the raw GSM pages from ETel, next to the phone's own cell broadcast application, so it
// sees every topic, also those that the phone's menu cannot show. This file has the parts that need no phone: the
// page format, the text decoding (GSM 7-bit with the extension table, UCS-2, 8-bit) and the joining of pages into
// messages without repeats; they are tested on the PC.
package cbs

import (
	"errors"
	"strings"
	"time"
	"unicode/utf16"
)

// PageSize is the size of one GSM cell broadcast page: 6 header bytes and 82 bytes of content.
const PageSize = 88

// ContentSize is the size of a page's content.
const ContentSize = 82

// Format is the data format of a page as ETel reports it.
type Format int

const (
	FormatUnspecified Format = 0
	FormatGSM         Format = 1 // 88-byte page of TS 23.041 9.4.1
	FormatWCDMA       Format = 3 // TS 25.324 (not decoded by this package)
)

// Page is one received page.
type Page struct {
	Serial  uint16 // serial number: geographical scope (2 bits), message code (10), update number (4)
	ID      uint16 // message identifier (topic)
	DCS     byte   // data coding scheme (TS 23.038 section 5)
	Number  int    // page number, 1..Total
	Total   int    // number of pages of the message, 1..15
	Content [ContentSize]byte
	Format  Format
}

// ErrShortPage is returned by ParsePage for less than PageSize bytes.
var ErrShortPage = errors.New("cbs: page shorter than 88 bytes")

// ParsePage reads an 88-byte GSM page. A page parameter of 0 is read as page 1 of 1 (TS 23.041 9.4.1.2.4).
func ParsePage(b []byte) (Page, error) {
	if len(b) < PageSize {
		return Page{}, ErrShortPage
	}
	p := Page{
		Serial: uint16(b[0])<<8 | uint16(b[1]),
		ID:     uint16(b[2])<<8 | uint16(b[3]),
		DCS:    b[4],
		Number: int(b[5] >> 4),
		Total:  int(b[5] & 0x0F),
		Format: FormatGSM,
	}
	if p.Number == 0 || p.Total == 0 || p.Number > p.Total {
		p.Number, p.Total = 1, 1
	}
	copy(p.Content[:], b[6:PageSize])
	return p, nil
}

// Scope is the geographical scope of the serial number (bits 15-14).
func (p Page) Scope() int { return int(p.Serial >> 14) }

// Code is the message code of the serial number (bits 13-4).
func (p Page) Code() int { return int(p.Serial>>4) & 0x3FF }

// Update is the update number of the serial number (bits 3-0).
func (p Page) Update() int { return int(p.Serial & 0x0F) }

// Geographical scopes (TS 23.041 9.4.1.2.1).
const (
	ScopeCellImmediate = 0 // cell wide, display at once
	ScopePLMN          = 1
	ScopeLocationArea  = 2
	ScopeCell          = 3
)

// Message is a whole message: its pages joined and decoded.
type Message struct {
	ID       uint16
	Serial   uint16
	DCS      byte
	Language string // ISO 639 code from the DCS or the language indication, "" when not given
	Text     string
	Pages    int
	Received time.Time // when its last missing page came
}

// Scope, Code and Update are the parts of the serial number (see Page).
func (m Message) Scope() int  { return int(m.Serial >> 14) }
func (m Message) Code() int   { return int(m.Serial>>4) & 0x3FF }
func (m Message) Update() int { return int(m.Serial & 0x0F) }

// Immediate reports whether the network asks for display at once (geographical scope 0).
func (m Message) Immediate() bool { return m.Scope() == ScopeCellImmediate }

// Warning reports whether the identifier is in the public warning range 4352-6399 (0x1100-0x18FF, TS 23.041
// 9.4.1.2.2: CMAS, EU-Alert, ETWS and national systems such as NL-Alert's 4371).
func (m Message) Warning() bool { return IsWarning(m.ID) }

// IsWarning reports whether id is in the public warning range 4352-6399.
func IsWarning(id uint16) bool { return id >= 0x1100 && id <= 0x18FF }

// ---- text decoding

type alphabet int

const (
	alphaGSM7 alphabet = iota
	alpha8bit
	alphaUCS2
)

var groupLang = [16]string{"de", "en", "it", "fr", "es", "nl", "sv", "da", "pt", "fi", "no", "el", "tr", "hu", "pl", ""}
var group2Lang = [16]string{"cs", "he", "ar", "ru", "is"}

// coding reads the DCS (TS 23.038 section 5): the alphabet, the language it names (if any) and whether the text
// starts with a language indication (DCS 0x10: 2 characters and CR in GSM 7-bit; 0x11: 2 packed GSM 7-bit
// characters, then UCS-2).
func coding(dcs byte) (a alphabet, lang string, indication bool) {
	switch hi := dcs >> 4; {
	case hi == 0x0:
		return alphaGSM7, groupLang[dcs&0x0F], false
	case dcs == 0x10:
		return alphaGSM7, "", true
	case dcs == 0x11:
		return alphaUCS2, "", true
	case hi == 0x2:
		return alphaGSM7, group2Lang[dcs&0x0F], false
	case hi >= 0x4 && hi <= 0x7, hi == 0x9: // general data coding (bit 5 compressed: not supported), with UDH (9)
		switch (dcs >> 2) & 0x03 {
		case 1:
			return alpha8bit, "", false
		case 2:
			return alphaUCS2, "", false
		}
		return alphaGSM7, "", false
	case hi == 0xF:
		if dcs&0x04 != 0 {
			return alpha8bit, "", false
		}
		return alphaGSM7, "", false
	}
	return alphaGSM7, "", false // reserved values: the default alphabet (TS 23.038)
}

// GSM 03.38 default alphabet, basic table, and the extension table (after the escape 0x1B).
const gsm7Basic = "@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞ\x1bÆæßÉ !\"#¤%&'()*+,-./0123456789:;<=>?" +
	"¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà"

var gsm7Table = []rune(gsm7Basic)

var gsm7Ext = map[byte]rune{0x0A: '\f', 0x14: '^', 0x28: '{', 0x29: '}', 0x2F: '\\', 0x3C: '[', 0x3D: '~',
	0x3E: ']', 0x40: '|', 0x65: '€'}

// unpack7 returns the septets packed in b (TS 23.038 6.1.2.1.1).
func unpack7(b []byte, n int) []byte {
	out := make([]byte, 0, n)
	var acc uint32
	bits := 0
	for _, x := range b {
		acc |= uint32(x) << bits
		bits += 8
		for bits >= 7 && len(out) < n {
			out = append(out, byte(acc&0x7F))
			acc >>= 7
			bits -= 7
		}
	}
	return out
}

func gsm7Text(septets []byte) string {
	var sb strings.Builder
	for i := 0; i < len(septets); i++ {
		s := septets[i]
		if s == 0x1B && i+1 < len(septets) {
			i++
			if r, ok := gsm7Ext[septets[i]]; ok {
				sb.WriteRune(r)
			} else {
				sb.WriteRune(gsm7Table[septets[i]]) // unknown extension: the basic character (TS 23.038)
			}
			continue
		}
		sb.WriteRune(gsm7Table[s])
	}
	return sb.String()
}

// padding: a page ends with CR characters (GSM 7-bit) or CR / zero characters (UCS-2, 8-bit)
func trimPadding(s string) string { return strings.TrimRight(s, "\r\x00") }

// Decode returns the text of the contents of a message's pages in order, and the language named by the DCS or the
// language indication. Each page holds 93 GSM 7-bit characters, 41 UCS-2 characters or 82 bytes.
func Decode(dcs byte, contents [][ContentSize]byte) (text, lang string) {
	a, lang, ind := coding(dcs)
	var sb strings.Builder
	for i, c := range contents {
		var s string
		switch a {
		case alphaGSM7:
			s = gsm7Text(unpack7(c[:], 93))
			if r := []rune(s); ind && i == 0 && len(r) >= 2 {
				lang, s = strings.ToLower(string(r[:2])), strings.TrimPrefix(string(r[2:]), "\r")
			}
		case alphaUCS2:
			b := c[:]
			if ind && i == 0 {
				lang = strings.ToLower(gsm7Text(unpack7(b[:2], 2)))
				b = b[2:]
			}
			u := make([]uint16, 0, len(b)/2)
			for k := 0; k+1 < len(b); k += 2 {
				u = append(u, uint16(b[k])<<8|uint16(b[k+1]))
			}
			s = string(utf16.Decode(u))
		case alpha8bit:
			s = latin1(c[:])
		}
		sb.WriteString(trimPadding(s))
	}
	return sb.String(), lang
}

func latin1(b []byte) string {
	r := make([]rune, len(b))
	for i, x := range b {
		r[i] = rune(x)
	}
	return string(r)
}

// ---- joining pages

// Joiner joins pages into messages and drops repeats: the network sends a message again and again (every repetition
// period), and the phone shows a message identifier and serial number only once (TS 23.041 8). A message with a
// changed update number is a new message.
type Joiner struct {
	// Topics, when not nil, are the only message identifiers passed on.
	Topics map[uint16]bool
	// Keep is how long a message counts as seen (default 24 h); MaxAge drops an incomplete message whose pages stop
	// coming (default 30 min).
	Keep, MaxAge time.Duration

	parts map[key]*part
	seen  map[key]time.Time
}

type key struct{ id, serial uint16 }

type part struct {
	dcs      byte
	total    int
	have     uint16
	contents [15][ContentSize]byte
	first    time.Time
}

// Add takes one page received at time now and returns a message when the page completes one that was not seen
// before.
func (j *Joiner) Add(p Page, now time.Time) (Message, bool) {
	if p.Format != FormatGSM || (j.Topics != nil && !j.Topics[p.ID]) {
		return Message{}, false
	}
	if j.parts == nil {
		j.parts, j.seen = map[key]*part{}, map[key]time.Time{}
	}
	j.expire(now)
	k := key{p.ID, p.Serial}
	if _, ok := j.seen[k]; ok {
		return Message{}, false
	}
	pt := j.parts[k]
	if pt == nil || pt.total != p.Total || pt.dcs != p.DCS {
		pt = &part{dcs: p.DCS, total: p.Total, first: now}
		j.parts[k] = pt
	}
	pt.contents[p.Number-1] = p.Content
	pt.have |= 1 << (p.Number - 1)
	if pt.have != 1<<pt.total-1 {
		return Message{}, false
	}
	delete(j.parts, k)
	j.seen[k] = now
	text, lang := Decode(pt.dcs, pt.contents[:pt.total])
	return Message{ID: p.ID, Serial: p.Serial, DCS: pt.dcs, Language: lang, Text: text, Pages: pt.total,
		Received: now}, true
}

// Forget makes the joiner pass a message with this identifier and serial number on again.
func (j *Joiner) Forget(id, serial uint16) { delete(j.seen, key{id, serial}) }

func (j *Joiner) expire(now time.Time) {
	keep, maxAge := j.Keep, j.MaxAge
	if keep == 0 {
		keep = 24 * time.Hour
	}
	if maxAge == 0 {
		maxAge = 30 * time.Minute
	}
	for k, t := range j.seen {
		if now.Sub(t) > keep {
			delete(j.seen, k)
		}
	}
	for k, pt := range j.parts {
		if now.Sub(pt.first) > maxAge {
			delete(j.parts, k)
		}
	}
}
