// godbg: a gdb server for the phone. It starts a program under the debugger (the godbg kernel driver, driver/),
// stops it at its entry point and waits for gdb on a TCP port:
//
//	godbg [-p PORT] PROGRAM [ARGS...]          (on the phone; default port 2345)
//	gdb PROGRAM.debug.elf -ex "target remote PHONE:2345"   (on the PC)
//
// One thread is shown to gdb: the one that stopped last. Breakpoints only in the program's own code (EXE): the kernel
// writes them for every process that runs that code. No interrupt (Ctrl-C) and no hardware step: gdb steps in
// software. README.md.
package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	_ "gosym/symbian" // the Symbian network driver for net.Listen
	"gosym/symbian/kdriver"
)

const (
	fnAttach = iota
	fnDetach
	fnPoll
	fnSetRegs
	fnResume
	fnRead
	fnWrite
	fnBreak
	fnUnbreak
)

// Breakpoint instructions: permanently undefined in both states (the kernel reports exception code 2 with the pc on
// the instruction).
const (
	armBreak   = 0xe7f001f0
	thumbBreak = 0xde01
)

var le = binary.LittleEndian

func main() {
	args := os.Args[1:]
	port := 2345
	if len(args) >= 2 && args[0] == "-p" {
		port, _ = strconv.Atoi(args[1])
		args = args[2:]
	}
	if len(args) < 1 {
		fmt.Println("usage: godbg [-p PORT] PROGRAM [ARGS...]")
		os.Exit(2)
	}
	if err := run(args[0], strings.Join(args[1:], " "), port); err != nil {
		fmt.Println("godbg:", err)
		os.Exit(1)
	}
}

func run(prog, progArgs string, port int) error {
	ch, err := kdriver.Open("godbg")
	if err != nil {
		return fmt.Errorf("open godbg.ldd: %v", err)
	}
	defer ch.Close()
	ph, th, r := createProcess(prog, progArgs)
	if r != 0 {
		return fmt.Errorf("create %s: %d", prog, r)
	}
	in := make([]byte, 8)
	le.PutUint32(in, uint32(th))
	le.PutUint32(in[4:], uint32(ph))
	if _, _, err := ch.Call(fnAttach, in, 0); err != nil {
		killProcess()
		return fmt.Errorf("attach: %v", err)
	}
	t := &driverTarget{ch: ch, breaks: map[uint32][]byte{}}
	defer t.Detach()
	code, codeSize, data, r := memInfo()
	if r != 0 {
		killProcess()
		return fmt.Errorf("memory info: %d", r)
	}
	t.code, t.codeSize, t.data = code, codeSize, data
	entry, err := entryOffset(prog)
	if err != nil {
		killProcess()
		return err
	}
	fmt.Printf("%s: pid %d, code %#x +%#x, data %#x, entry %#x\n", prog, processID(), code, codeSize, data, code+entry)

	// Run to the entry point: a breakpoint there (ARM or Thumb by the instruction), resume, wait for the stop.
	stop, err := t.runTo(code + entry)
	if err != nil {
		killProcess()
		return err
	}
	fmt.Printf("stopped at the entry point; waiting for gdb on port %d\n", port)

	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		killProcess()
		return fmt.Errorf("listen: %v", err)
	}
	defer ln.Close()
	conn, err := ln.Accept()
	if err != nil {
		killProcess()
		return err
	}
	defer conn.Close()
	fmt.Println("gdb connected from", conn.RemoteAddr())
	s := NewSession(conn, t, stop)
	s.Log = func(m string) { fmt.Println(m) }
	err = s.Serve()
	fmt.Println("gdb session ended:", err)
	return nil
}

// entryOffset reads the E32 image header of the program (iEntryPoint at 0x48: an offset into the code).
func entryOffset(prog string) (uint32, error) {
	name := prog
	if !strings.Contains(strings.ToLower(name), ".exe") {
		name += ".exe"
	}
	cands := []string{name}
	if !strings.ContainsAny(name, `\/:`) {
		cands = []string{`c:\sys\bin\` + name, `e:\sys\bin\` + name, `z:\sys\bin\` + name}
	}
	for _, c := range cands {
		f, err := os.Open(c)
		if err != nil {
			continue
		}
		h := make([]byte, 0x50)
		_, err = f.Read(h)
		f.Close()
		if err == nil && le.Uint32(h[0x10:]) == 0x434f5045 { // "EPOC"
			return le.Uint32(h[0x48:]), nil
		}
	}
	return 0, fmt.Errorf("cannot read the E32 header of %s", prog)
}

// driverTarget is the debugged process through godbg.ldd.
type driverTarget struct {
	ch             *kdriver.Channel
	code, codeSize uint32
	data           uint32
	breaks         map[uint32][]byte // address -> the original bytes
	stop           uint32            // token of the current stop (0: running)
	regs           [17]uint32
	detached       bool
}

func (t *driverTarget) call(fn int, in []byte, outMax int) ([]byte, error) {
	out, _, err := t.ch.Call(fn, in, outMax)
	return out, err
}

// runTo plants a temporary breakpoint at addr, resumes the new process and waits for it to stop there.
func (t *driverTarget) runTo(addr uint32) (string, error) {
	ins, err := t.rawRead(addr, 4)
	if err != nil {
		return "", fmt.Errorf("read the entry point: %v", err)
	}
	kind := 2
	if le.Uint32(ins)>>28 == 0xe { // an unconditional ARM instruction
		kind = 4
	}
	if err := t.SetBreak(addr, kind); err != nil {
		return "", fmt.Errorf("breakpoint at the entry point: %v", err)
	}
	resumeProcess()
	for i := 0; i < 1000; i++ {
		if stop, ok := t.pollStop(); ok {
			t.ClearBreak(addr)
			if t.regs[15] != addr {
				return stop, fmt.Errorf("stopped at %#x, not at the entry point", t.regs[15])
			}
			return stop, nil
		}
		if ended, typ, reason := processExited(); ended {
			return "", fmt.Errorf("the program ended before its entry point (%d, %d)", typ, reason)
		}
		time.Sleep(10 * time.Millisecond)
	}
	return "", errors.New("the program did not reach its entry point in 10 s")
}

// pollStop takes a stop from the driver: the stop reply for gdb.
func (t *driverTarget) pollStop() (string, bool) {
	out, err := t.call(fnPoll, nil, 12+17*4)
	if err != nil || len(out) != 12+17*4 {
		return "", false
	}
	t.stop = le.Uint32(out)
	exc, fault := le.Uint32(out[4:]), le.Uint32(out[8:])
	for i := range t.regs {
		t.regs[i] = le.Uint32(out[12+4*i:])
	}
	sig := 11 // SIGSEGV: aborts
	if exc == 2 {
		sig = 4 // SIGILL
		if _, ok := t.breaks[t.regs[15]]; ok {
			sig = 5 // SIGTRAP: one of our breakpoints
		}
	}
	_ = fault
	return fmt.Sprintf("T%02xthread:1;0f:%s;0d:%s;", sig, le32hex(t.regs[15]), le32hex(t.regs[13])), true
}

func (t *driverTarget) Regs() ([17]uint32, error) {
	if t.stop == 0 {
		return t.regs, errors.New("running")
	}
	return t.regs, nil
}

func (t *driverTarget) SetRegs(r [17]uint32) error {
	if t.stop == 0 {
		return errors.New("running")
	}
	in := make([]byte, 4+17*4)
	le.PutUint32(in, t.stop)
	for i, v := range r {
		le.PutUint32(in[4+4*i:], v)
	}
	if _, err := t.call(fnSetRegs, in, 0); err != nil {
		return err
	}
	t.regs = r
	t.regs[16] = (t.regs[16] &^ 0xf0000020) | (r[16] & 0xf0000020)
	return nil
}

func (t *driverTarget) rawRead(addr uint32, n int) ([]byte, error) {
	in := make([]byte, 8)
	le.PutUint32(in, addr)
	le.PutUint32(in[4:], uint32(n))
	b, err := t.call(fnRead, in, n)
	if err == nil && len(b) != n {
		err = errors.New("short read")
	}
	return b, err
}

// ReadMem shows the original bytes where breakpoints are.
func (t *driverTarget) ReadMem(addr uint32, n int) ([]byte, error) {
	b, err := t.rawRead(addr, n)
	if err != nil {
		return nil, err
	}
	for a, orig := range t.breaks {
		for i, o := range orig {
			if p := a + uint32(i); p >= addr && p < addr+uint32(n) {
				b[p-addr] = o
			}
		}
	}
	return b, nil
}

func (t *driverTarget) WriteMem(addr uint32, b []byte) error {
	in := make([]byte, 4, 4+len(b))
	le.PutUint32(in, addr)
	_, err := t.call(fnWrite, append(in, b...), 0)
	return err
}

func (t *driverTarget) SetBreak(addr uint32, kind int) error {
	if addr < t.code || addr >= t.code+t.codeSize {
		return fmt.Errorf("%#x is outside the program's code (shared code: other processes would stop)", addr)
	}
	if _, ok := t.breaks[addr]; ok {
		return nil
	}
	size, value := 2, uint32(thumbBreak)
	if kind == 4 {
		size, value = 4, armBreak
	}
	orig, err := t.rawRead(addr, size)
	if err != nil {
		return err
	}
	in := make([]byte, 12)
	le.PutUint32(in, addr)
	le.PutUint32(in[4:], uint32(size))
	le.PutUint32(in[8:], value)
	if _, err := t.call(fnBreak, in, 0); err != nil {
		return err
	}
	t.breaks[addr] = orig
	return nil
}

func (t *driverTarget) ClearBreak(addr uint32) error {
	if _, ok := t.breaks[addr]; !ok {
		return nil
	}
	delete(t.breaks, addr)
	in := make([]byte, 4)
	le.PutUint32(in, addr)
	_, err := t.call(fnUnbreak, in, 0)
	return err
}

func (t *driverTarget) Continue(sig int) error {
	if t.stop == 0 {
		return errors.New("running")
	}
	in := make([]byte, 8)
	le.PutUint32(in, t.stop)
	if sig != 0 {
		le.PutUint32(in[4:], 1)
	}
	_, err := t.call(fnResume, in, 0)
	t.stop = 0
	return err
}

// Poll: a stop reply when a thread stopped; "W00"/"X.." when the program ended.
func (t *driverTarget) Poll() (string, bool) {
	if stop, ok := t.pollStop(); ok {
		return stop, false
	}
	if ended, typ, reason := processExited(); ended {
		if typ == 2 { // panic: as a signal
			return "X06", true
		}
		return fmt.Sprintf("W%02x", reason&0xff), true
	}
	time.Sleep(15 * time.Millisecond)
	return "", false
}

func (t *driverTarget) Detach() error {
	if t.detached {
		return nil
	}
	t.detached = true
	_, err := t.call(fnDetach, nil, 0) // the driver removes the breakpoints and lets stopped threads go on
	t.breaks = map[uint32][]byte{}
	return err
}

func (t *driverTarget) Kill() error {
	t.Detach()
	killProcess()
	return nil
}

func (t *driverTarget) Segments() (uint32, uint32) { return t.code, t.data }
