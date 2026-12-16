// goprof-report: the PC side of goprof (../README.md). Reads a profile that goprof wrote on the phone and prints the
// samples per code segment, per thread and per function. Functions come from the ELF files given with -elf (gosym
// builds: build/gosym/sym/build/NAME.elf; the code segment is matched by the ELF's base name); other code is shown
// as its file and an offset bucket.
//
//	go run . [-elf FILE.elf]... [-thread SUBSTRING] [-n 25] [-bucket 256] PROFILE
package main

import (
	"bufio"
	"debug/elf"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type seg struct {
	base, size uint32
	name       string
	syms       *symtab // nil: no ELF
}

type sample struct {
	pc, thread uint32
	n          int
}

type profile struct {
	header  []string
	segs    []*seg
	threads map[uint32]string
	samples []sample
}

func parse(r io.Reader) (*profile, error) {
	p := &profile{threads: map[uint32]string{}}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	hex := func(s string) uint32 { v, _ := strconv.ParseUint(s, 16, 32); return uint32(v) }
	first := true
	for sc.Scan() {
		l := sc.Text()
		f := strings.Fields(l)
		if first {
			if l != "goprof 1" {
				return nil, fmt.Errorf("not a goprof profile")
			}
			first = false
			continue
		}
		switch {
		case len(f) >= 4 && (f[0] == "seg" || f[0] == "rom"):
			p.segs = append(p.segs, &seg{base: hex(f[1]), size: hex(f[2]), name: strings.Join(f[3:], " ")})
		case len(f) >= 3 && f[0] == "thread":
			p.threads[hex(f[1])] = strings.Join(f[2:], " ")
		case len(f) == 4 && f[0] == "s":
			n, _ := strconv.Atoi(f[3])
			p.samples = append(p.samples, sample{hex(f[1]), hex(f[2]), n})
		case len(f) > 0:
			p.header = append(p.header, l)
		}
	}
	if first {
		return nil, fmt.Errorf("empty profile")
	}
	// code segment records first, then the ROM directory: a ROM file that has a code segment appears once
	sort.SliceStable(p.segs, func(i, j int) bool { return p.segs[i].base < p.segs[j].base })
	return p, sc.Err()
}

func (p *profile) seg(pc uint32) *seg {
	i := sort.Search(len(p.segs), func(i int) bool { return p.segs[i].base > pc }) - 1
	for ; i >= 0; i-- { // overlapping entries (a segment and its ROM file): the first that holds pc
		if pc < p.segs[i].base+p.segs[i].size {
			return p.segs[i]
		}
		if p.segs[i].base+0x1000000 < pc {
			break
		}
	}
	return nil
}

type symtab struct {
	text  uint64 // the ELF's .text address (the code segment's base)
	addrs []uint64
	names []string
	ends  []uint64
}

func loadELF(path string) (*symtab, error) {
	f, err := elf.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	t := &symtab{}
	if s := f.Section(".text"); s != nil {
		t.text = s.Addr
	} else {
		return nil, fmt.Errorf("%s: no .text", path)
	}
	syms, err := f.Symbols()
	if err != nil {
		return nil, err
	}
	type fn struct {
		a, e uint64
		n    string
	}
	var fns []fn
	for _, s := range syms {
		if elf.ST_TYPE(s.Info) != elf.STT_FUNC || s.Value == 0 {
			continue
		}
		a := s.Value &^ 1 // Thumb bit
		fns = append(fns, fn{a, a + s.Size, s.Name})
	}
	sort.Slice(fns, func(i, j int) bool { return fns[i].a < fns[j].a })
	for _, x := range fns {
		t.addrs, t.ends, t.names = append(t.addrs, x.a), append(t.ends, x.e), append(t.names, x.n)
	}
	return t, nil
}

// name of the function at ELF address a, or "".
func (t *symtab) name(a uint64) string {
	i := sort.Search(len(t.addrs), func(i int) bool { return t.addrs[i] > a }) - 1
	if i < 0 || (t.ends[i] > t.addrs[i] && a >= t.ends[i]) {
		return ""
	}
	return t.names[i]
}

// where names the function (or file+bucket) of pc.
func (p *profile) where(pc uint32, bucket uint32) string {
	s := p.seg(pc)
	if s == nil {
		return fmt.Sprintf("? %#x", pc&^(bucket-1))
	}
	file := filepath.Base(strings.ReplaceAll(s.name, `\`, "/"))
	if s.syms != nil {
		if n := s.syms.name(s.syms.text + uint64(pc-s.base)); n != "" {
			return n + " (" + file + ")"
		}
	}
	return fmt.Sprintf("%s+%#x", file, (pc-s.base)&^(bucket-1))
}

type count struct {
	k string
	n int
}

func top(m map[string]int, n int) []count {
	var l []count
	for k, v := range m {
		l = append(l, count{k, v})
	}
	sort.Slice(l, func(i, j int) bool { return l[i].n > l[j].n || l[i].n == l[j].n && l[i].k < l[j].k })
	if len(l) > n {
		l = l[:n]
	}
	return l
}

type elfFlags []string

func (e *elfFlags) String() string     { return strings.Join(*e, ",") }
func (e *elfFlags) Set(s string) error { *e = append(*e, s); return nil }

func main() {
	var elfs elfFlags
	flag.Var(&elfs, "elf", "ELF with symbols of a program or DLL (repeatable)")
	thread := flag.String("thread", "", "only samples of threads whose name contains this")
	n := flag.Int("n", 25, "lines per table")
	bucket := flag.Uint("bucket", 256, "offset bucket for code without symbols (a power of two)")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: goprof-report [-elf FILE]... [-thread S] [-n N] PROFILE")
		os.Exit(2)
	}
	f, err := os.Open(flag.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	p, err := parse(f)
	f.Close()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := attach(p, elfs); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Print(report(p, *thread, *n, uint32(*bucket)))
}

// attach gives each code segment whose file matches an ELF's base name (vfptest.elf -> vfptest.exe, .dll, .ldd)
// that ELF's symbols.
func attach(p *profile, elfs []string) error {
	for _, path := range elfs {
		t, err := loadELF(path)
		if err != nil {
			return err
		}
		stem := strings.ToLower(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
		found := false
		for _, s := range p.segs {
			file := strings.ToLower(filepath.Base(strings.ReplaceAll(s.name, `\`, "/")))
			if strings.TrimSuffix(file, filepath.Ext(file)) == stem {
				s.syms, found = t, true
			}
		}
		if !found {
			fmt.Fprintf(os.Stderr, "goprof-report: no code segment for %s in the profile\n", path)
		}
	}
	return nil
}

func report(p *profile, thread string, n int, bucket uint32) string {
	var b strings.Builder
	for _, h := range p.header {
		fmt.Fprintln(&b, h)
	}
	perSeg, perThread, perFn := map[string]int{}, map[string]int{}, map[string]int{}
	total := 0
	for _, s := range p.samples {
		tn := p.threads[s.thread]
		if thread != "" && !strings.Contains(tn, thread) {
			continue
		}
		total += s.n
		sg := "?"
		if x := p.seg(s.pc); x != nil {
			sg = x.name
		}
		perSeg[sg] += s.n
		perThread[tn] += s.n
		perFn[p.where(s.pc, bucket)] += s.n
	}
	pct := func(v int) float64 { return 100 * float64(v) / float64(max(total, 1)) }
	fmt.Fprintf(&b, "\n%d samples", total)
	if thread != "" {
		fmt.Fprintf(&b, " of threads with %q", thread)
	}
	b.WriteString("\n")
	for _, t := range []struct {
		title string
		m     map[string]int
	}{{"code segment", perSeg}, {"thread", perThread}, {"function", perFn}} {
		fmt.Fprintf(&b, "\n%-8s %s\n", "samples", t.title)
		for _, c := range top(t.m, n) {
			fmt.Fprintf(&b, "%6.2f%%  %s\n", pct(c.n), c.k)
		}
	}
	return b.String()
}
