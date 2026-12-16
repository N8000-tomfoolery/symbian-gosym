package main

// gdb's remote serial protocol (the parts gdb needs for an ARM user process, all-stop, one thread).

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

// Target is the debugged process as the protocol sees it. Regs, SetRegs: of the thread that stopped last.
type Target interface {
	Regs() ([17]uint32, error) // r0..r12, sp, lr, pc, cpsr
	SetRegs([17]uint32) error
	ReadMem(addr uint32, n int) ([]byte, error)
	WriteMem(addr uint32, b []byte) error
	SetBreak(addr uint32, kind int) error // kind: 2 Thumb, 3 32-bit Thumb, 4 ARM
	ClearBreak(addr uint32) error
	Continue(signal int) error      // signal != 0: let the exception take its course
	Poll() (stop string, done bool) // while running: a stop reply when the target stopped, done when it ended
	Detach() error
	Kill() error
	Segments() (text, data uint32) // load addresses of the code segment and the data segment (qOffsets)
}

const targetXML = `<?xml version="1.0"?>
<!DOCTYPE target SYSTEM "gdb-target.dtd">
<target version="1.0">
<architecture>arm</architecture>
<feature name="org.gnu.gdb.arm.core">
<reg name="r0" bitsize="32"/><reg name="r1" bitsize="32"/><reg name="r2" bitsize="32"/><reg name="r3" bitsize="32"/>
<reg name="r4" bitsize="32"/><reg name="r5" bitsize="32"/><reg name="r6" bitsize="32"/><reg name="r7" bitsize="32"/>
<reg name="r8" bitsize="32"/><reg name="r9" bitsize="32"/><reg name="r10" bitsize="32"/><reg name="r11" bitsize="32"/>
<reg name="r12" bitsize="32"/><reg name="sp" bitsize="32" type="data_ptr"/><reg name="lr" bitsize="32"/>
<reg name="pc" bitsize="32" type="code_ptr"/><reg name="cpsr" bitsize="32" regnum="25"/>
</feature>
</target>
`

// Session is one gdb connection.
type Session struct {
	t       Target
	rw      *bufio.ReadWriter
	conn    net.Conn
	noAck   bool
	running bool
	last    string // the last stop reply (for "?")
	Log     func(string)
}

// NewSession: the target is stopped and stop is its stop reply.
func NewSession(conn net.Conn, t Target, stop string) *Session {
	return &Session{t: t, conn: conn, rw: bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn)),
		last: stop, Log: func(string) {}}
}

// errDone ends Serve without an error (detach, kill, the program ended).
var errDone = errors.New("done")

// Serve answers gdb until it detaches, kills the program, the program ends or the connection breaks.
func (s *Session) Serve() error {
	for {
		if s.running {
			if err := s.waitRunning(); err != nil {
				if err == errDone {
					return nil
				}
				return err
			}
			continue
		}
		pkt, err := s.readPacket(time.Time{})
		if err != nil {
			return err
		}
		if err := s.handle(pkt); err != nil {
			if err == errDone {
				return nil
			}
			return err
		}
	}
}

// waitRunning polls the target and watches gdb for an interrupt (0x03, not supported: logged) until it stops.
func (s *Session) waitRunning() error {
	for {
		stop, done := s.t.Poll()
		if stop != "" {
			s.running = false
			s.last = stop
			if err := s.send(stop); err != nil {
				return err
			}
			if done {
				return errDone
			}
			return nil
		}
		s.conn.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
		b, err := s.rw.ReadByte()
		s.conn.SetReadDeadline(time.Time{})
		if err == nil && b == 0x03 {
			s.Log("interrupt from gdb: not supported (set a breakpoint instead)")
		} else if err != nil && !isTimeout(err) {
			return err
		}
	}
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

func (s *Session) readPacket(deadline time.Time) (string, error) {
	for {
		b, err := s.rw.ReadByte()
		if err != nil {
			return "", err
		}
		switch b {
		case '$':
		case 0x03:
			continue // interrupt while stopped: nothing to do
		default:
			continue // '+', '-' acks and noise
		}
		var data []byte
		for {
			c, err := s.rw.ReadByte()
			if err != nil {
				return "", err
			}
			if c == '#' {
				break
			}
			data = append(data, c)
		}
		cs := make([]byte, 2)
		if _, err := io.ReadFull(s.rw, cs); err != nil {
			return "", err
		}
		var sum byte
		for _, c := range data {
			sum += c
		}
		if want, err := strconv.ParseUint(string(cs), 16, 8); err != nil || byte(want) != sum {
			if !s.noAck {
				s.rw.WriteByte('-')
				s.rw.Flush()
			}
			continue
		}
		if !s.noAck {
			s.rw.WriteByte('+')
		}
		return unescape(data), nil
	}
}

func unescape(d []byte) string {
	var out []byte
	for i := 0; i < len(d); i++ {
		if d[i] == '}' && i+1 < len(d) {
			i++
			out = append(out, d[i]^0x20)
			continue
		}
		out = append(out, d[i])
	}
	return string(out)
}

func (s *Session) send(data string) error {
	var sum byte
	var b strings.Builder
	for i := 0; i < len(data); i++ {
		c := data[i]
		if c == '$' || c == '#' || c == '}' || c == '*' {
			b.WriteByte('}')
			c ^= 0x20
		}
		b.WriteByte(c)
	}
	esc := b.String()
	for i := 0; i < len(esc); i++ {
		sum += esc[i]
	}
	fmt.Fprintf(s.rw, "$%s#%02x", esc, sum)
	return s.rw.Flush()
}

func le32hex(v uint32) string {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, v)
	return hex.EncodeToString(b)
}

func parseLE32(h string) (uint32, error) {
	b, err := hex.DecodeString(h)
	if err != nil || len(b) != 4 {
		return 0, errors.New("bad register value")
	}
	return binary.LittleEndian.Uint32(b), nil
}

// regIndex maps gdb's register number to the Regs index (cpsr is 25 in the target description).
func regIndex(n int) int {
	switch {
	case n >= 0 && n <= 15:
		return n
	case n == 25:
		return 16
	}
	return -1
}

func (s *Session) handle(p string) error {
	reply := func(r string) error { return s.send(r) }
	if p == "" {
		return reply("")
	}
	switch p[0] {
	case '?':
		return reply(s.last)
	case 'g':
		r, err := s.t.Regs()
		if err != nil {
			return reply("E01")
		}
		var b strings.Builder
		for _, v := range r {
			b.WriteString(le32hex(v))
		}
		return reply(b.String())
	case 'G':
		r, err := s.t.Regs()
		if err != nil || len(p) < 1+17*8 {
			return reply("E01")
		}
		for i := range r {
			if r[i], err = parseLE32(p[1+8*i : 9+8*i]); err != nil {
				return reply("E01")
			}
		}
		if s.t.SetRegs(r) != nil {
			return reply("E01")
		}
		return reply("OK")
	case 'p':
		n, err := strconv.ParseInt(p[1:], 16, 32)
		i := regIndex(int(n))
		r, rerr := s.t.Regs()
		if err != nil || rerr != nil || i < 0 {
			return reply("xxxxxxxx")
		}
		return reply(le32hex(r[i]))
	case 'P':
		eq := strings.IndexByte(p, '=')
		if eq < 0 {
			return reply("E01")
		}
		n, err := strconv.ParseInt(p[1:eq], 16, 32)
		i := regIndex(int(n))
		r, rerr := s.t.Regs()
		v, verr := parseLE32(p[eq+1:])
		if err != nil || rerr != nil || verr != nil || i < 0 {
			return reply("E01")
		}
		r[i] = v
		if s.t.SetRegs(r) != nil {
			return reply("E01")
		}
		return reply("OK")
	case 'm':
		addr, n, ok := addrLen(p[1:])
		if !ok {
			return reply("E01")
		}
		b, err := s.t.ReadMem(addr, n)
		if err != nil {
			return reply("E01")
		}
		return reply(hex.EncodeToString(b))
	case 'M':
		colon := strings.IndexByte(p, ':')
		if colon < 0 {
			return reply("E01")
		}
		addr, n, ok := addrLen(p[1:colon])
		b, err := hex.DecodeString(p[colon+1:])
		if !ok || err != nil || len(b) != n || s.t.WriteMem(addr, b) != nil {
			return reply("E01")
		}
		return reply("OK")
	case 'Z', 'z':
		f := strings.Split(p[1:], ",")
		if len(f) < 3 || f[0] != "0" {
			return reply("") // only software breakpoints
		}
		addr, err1 := strconv.ParseUint(f[1], 16, 32)
		kind, err2 := strconv.ParseInt(f[2], 16, 32)
		if err1 != nil || err2 != nil {
			return reply("E01")
		}
		var err error
		if p[0] == 'Z' {
			err = s.t.SetBreak(uint32(addr), int(kind))
		} else {
			err = s.t.ClearBreak(uint32(addr))
		}
		if err != nil {
			s.Log(fmt.Sprintf("%c0 %#x: %v", p[0], addr, err))
			return reply("E01")
		}
		return reply("OK")
	case 'c':
		return s.cont(0)
	case 'C':
		sig, _ := strconv.ParseUint(strings.SplitN(p[1:], ";", 2)[0], 16, 8)
		return s.cont(int(sig))
	case 'D':
		s.t.Detach()
		reply("OK")
		return errDone
	case 'k':
		s.t.Kill()
		return errDone
	case 'H', 'T':
		return reply("OK")
	case 'v':
		switch {
		case p == "vCont?":
			return reply("vCont;c;C") // no step: gdb steps in software
		case strings.HasPrefix(p, "vCont;c"):
			return s.cont(0)
		case strings.HasPrefix(p, "vCont;C"):
			sig, _ := strconv.ParseUint(strings.SplitN(strings.TrimPrefix(p, "vCont;C"), ":", 2)[0], 16, 8)
			return s.cont(int(sig))
		case strings.HasPrefix(p, "vKill"):
			s.t.Kill()
			reply("OK")
			return errDone
		}
		return reply("")
	case 'q', 'Q':
		return s.query(p)
	}
	return reply("")
}

func (s *Session) cont(sig int) error {
	if err := s.t.Continue(sig); err != nil {
		return s.send("E01")
	}
	s.running = true
	return nil
}

func (s *Session) query(p string) error {
	reply := func(r string) error { return s.send(r) }
	switch {
	case strings.HasPrefix(p, "qSupported"):
		return reply("PacketSize=4000;qXfer:features:read+;QStartNoAckMode+")
	case p == "QStartNoAckMode":
		err := reply("OK")
		s.noAck = true
		return err
	case strings.HasPrefix(p, "qXfer:features:read:target.xml:"):
		off, n, ok := addrLen(strings.TrimPrefix(p, "qXfer:features:read:target.xml:"))
		if !ok {
			return reply("E01")
		}
		if int(off) >= len(targetXML) {
			return reply("l")
		}
		end := int(off) + n
		if end >= len(targetXML) {
			return reply("l" + targetXML[off:])
		}
		return reply("m" + targetXML[off:end])
	case p == "qOffsets":
		// TextSeg and DataSeg are the segments' load addresses (gdb relocates the ELF's two PT_LOAD segments to them):
		// code and read-only data together as E32 keeps them; data at the process's data address.
		text, data := s.t.Segments()
		return reply(fmt.Sprintf("TextSeg=%x;DataSeg=%x", text, data))
	case p == "qAttached":
		return reply("0") // we started it: kill on quit
	case p == "qC":
		return reply("QC1")
	case p == "qfThreadInfo":
		return reply("m1")
	case p == "qsThreadInfo":
		return reply("l")
	case strings.HasPrefix(p, "qSymbol"):
		return reply("OK")
	}
	return reply("")
}

// addrLen parses "ADDR,LEN" (hex).
func addrLen(s string) (uint32, int, bool) {
	f := strings.SplitN(s, ",", 2)
	if len(f) != 2 {
		return 0, 0, false
	}
	a, err1 := strconv.ParseUint(f[0], 16, 32)
	n, err2 := strconv.ParseUint(f[1], 16, 32)
	if err1 != nil || err2 != nil || n > 0x8000 {
		return 0, 0, false
	}
	return uint32(a), int(n), true
}
