// gocrash prints and saves crash reports (user-mode exceptions of any process) from gocrash.ldd (driver/):
//
//	gocrash [-d DIR] [-n COUNT] [-t SECONDS]     reports to DIR (default E:\crashes) until COUNT reports or SECONDS
//
// Each report: the thread, the exception, the registers, where the pc and lr are (a ROM file and offset, or RAM
// code), the code around the pc and the top of the stack with the words that point into ROM code named.
package main

import (
	"fmt"
	"os"
	"strconv"
	"time"

	_ "gosym/symbian"
	"gosym/symbian/kdriver"
	"gosym/symbian/kernel"
)

func main() {
	dir, count, secs := `e:\crashes`, 0, 0
	a := os.Args[1:]
	for len(a) >= 2 {
		switch a[0] {
		case "-d":
			dir = a[1]
		case "-n":
			count, _ = strconv.Atoi(a[1])
		case "-t":
			secs, _ = strconv.Atoi(a[1])
		}
		a = a[2:]
	}
	ch, err := kdriver.Open("gocrash")
	if err != nil {
		fmt.Println("open gocrash.ldd:", err)
		os.Exit(1)
	}
	defer ch.Close()
	os.MkdirAll(dir, 0755)
	rom := loadROM(kdriver.ROMRootDirectory())
	fmt.Printf("gocrash: watching (%d ROM files indexed), reports to %s\n", len(rom.files), dir)
	start := time.Now()
	for n := 0; count == 0 || n < count; {
		if secs > 0 && time.Since(start) > time.Duration(secs)*time.Second {
			break
		}
		b, _, err := ch.Call(0, nil, 1024)
		if err != nil {
			time.Sleep(300 * time.Millisecond)
			continue
		}
		c, err := kernel.ParseCrash(b)
		if err != nil {
			continue
		}
		n++
		text := format(c, rom)
		fmt.Print(text)
		name := fmt.Sprintf(`%s\crash-%d.txt`, dir, c.Ticks)
		if err := os.WriteFile(name, []byte(text), 0644); err != nil {
			fmt.Println("save:", err)
		}
	}
}

var excNames = map[int]string{0: "prefetch abort", 1: "data abort", 2: "undefined instruction"}

func format(c kernel.Crash, rom *romIndex) string {
	where := func(a uint32) string {
		if s := rom.name(a); s != "" {
			return s
		}
		if c.CodeBase != 0 && a >= c.CodeBase && a < c.CodeBase+c.CodeSize {
			return fmt.Sprintf("RAM code %#x+%#x", c.CodeBase, a-c.CodeBase)
		}
		return ""
	}
	s := fmt.Sprintf("crash in %s at tick %d: %s", c.Thread, c.Ticks, excNames[c.Exc])
	if c.Exc != 2 {
		s += fmt.Sprintf(" at %#x (fault status %#x)", c.Fault, c.FSR)
	}
	state := "ARM"
	if c.Regs[16]&0x20 != 0 {
		state = "Thumb"
	}
	s += fmt.Sprintf("\n  pc %#08x %s (%s)\n  lr %#08x %s\n  sp %#08x cpsr %#08x\n", c.Regs[15], where(c.Regs[15]), state,
		c.Regs[14], where(c.Regs[14]), c.Regs[13], c.Regs[16])
	for i := 0; i < 13; i++ {
		s += fmt.Sprintf("  r%-2d %#08x", i, c.Regs[i])
		if i%4 == 3 || i == 12 {
			s += "\n"
		}
	}
	if len(c.Code) > 0 {
		s += fmt.Sprintf("  code at %#08x: % x\n", c.CodeAt, c.Code)
	}
	s += fmt.Sprintf("  stack (%d words):\n", len(c.Stack))
	for i, w := range c.Stack {
		if n := where(w); n != "" {
			s += fmt.Sprintf("    sp+%#03x %#08x %s\n", 4*i, w, n)
		}
	}
	if c.Lost > 0 {
		s += fmt.Sprintf("  (%d earlier reports lost)\n", c.Lost)
	}
	return s
}
