// insncount-report: executed instructions of one program per function, from insncount's counts (../plugin), for one
// or more builds side by side (README.md in ..).
//
//	go run . [-n 30] NAME=COUNTS,CODEBASE,ELF...
//
// COUNTS: the plugin's output; CODEBASE: the program's code address in that run (hex, qembian's "SYBCODE: ...
// code=ADDR+SIZE" line); ELF: the build's ELF with symbols (gosym: build/gosym/sym/build/NAME.elf). The first build is
// the reference: the other columns show their change against it.
package main

import (
	"bufio"
	"debug/elf"
	"flag"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

type build struct {
	name    string
	total   uint64            // instructions in the program's code
	all     uint64            // all instructions of the run
	perFunc map[string]uint64 // function -> instructions
}

type symtab struct {
	text        uint64
	addrs, ends []uint64
	names       []string
	textEnd     uint64
}

func loadELF(path string) (*symtab, error) {
	f, err := elf.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	s := f.Section(".text")
	if s == nil {
		return nil, fmt.Errorf("%s: no .text", path)
	}
	t := &symtab{text: s.Addr, textEnd: s.Addr + s.Size}
	syms, err := f.Symbols()
	if err != nil {
		return nil, err
	}
	type fn struct {
		a, e uint64
		n    string
	}
	var fns []fn
	for _, y := range syms {
		if elf.ST_TYPE(y.Info) != elf.STT_FUNC || y.Value == 0 {
			continue
		}
		a := y.Value &^ 1
		fns = append(fns, fn{a, a + y.Size, y.Name})
	}
	sort.Slice(fns, func(i, j int) bool { return fns[i].a < fns[j].a })
	for _, x := range fns {
		t.addrs, t.ends, t.names = append(t.addrs, x.a), append(t.ends, x.e), append(t.names, x.n)
	}
	return t, nil
}

func (t *symtab) name(a uint64) string {
	i := sort.Search(len(t.addrs), func(i int) bool { return t.addrs[i] > a }) - 1
	if i < 0 || (t.ends[i] > t.addrs[i] && a >= t.ends[i]) {
		return fmt.Sprintf("?%#x", a)
	}
	return t.names[i]
}

// load reads one build: NAME=COUNTS,CODEBASE,ELF.
func load(arg string) (*build, error) {
	eq := strings.IndexByte(arg, '=')
	if eq < 1 {
		return nil, fmt.Errorf("%q: want NAME=COUNTS,CODEBASE,ELF", arg)
	}
	p := strings.Split(arg[eq+1:], ",")
	if len(p) != 3 {
		return nil, fmt.Errorf("%q: want NAME=COUNTS,CODEBASE,ELF", arg)
	}
	base, err := strconv.ParseUint(strings.TrimPrefix(p[1], "0x"), 16, 64)
	if err != nil {
		return nil, err
	}
	st, err := loadELF(p[2])
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p[0])
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b := &build{name: arg[:eq], perFunc: map[string]uint64{}}
	size := st.textEnd - st.text
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fl := strings.Fields(sc.Text())
		if len(fl) != 2 {
			continue
		}
		n, _ := strconv.ParseUint(fl[1], 10, 64)
		if fl[0] == "total" {
			b.all = n
			continue
		}
		a, err := strconv.ParseUint(fl[0], 16, 64)
		if err != nil || a < base || a >= base+size {
			continue
		}
		b.total += n
		b.perFunc[st.name(a-base+st.text)] += n
	}
	return b, sc.Err()
}

func main() {
	n := flag.Int("n", 30, "functions to list")
	flag.Parse()
	var builds []*build
	for _, a := range flag.Args() {
		b, err := load(a)
		if err != nil {
			fmt.Fprintln(os.Stderr, "insncount-report:", err)
			os.Exit(1)
		}
		builds = append(builds, b)
	}
	if len(builds) == 0 {
		fmt.Fprintln(os.Stderr, "usage: insncount-report [-n N] NAME=COUNTS,CODEBASE,ELF...")
		os.Exit(2)
	}
	fmt.Print(report(builds, *n))
}

func pct(v, ref uint64) string {
	if ref == 0 {
		return "      "
	}
	return fmt.Sprintf("%+5.1f%%", 100*(float64(v)-float64(ref))/float64(ref))
}

func report(builds []*build, n int) string {
	var b strings.Builder
	ref := builds[0]
	fmt.Fprintf(&b, "%-44s", "instructions (millions)")
	for _, x := range builds {
		fmt.Fprintf(&b, " %16s", x.name)
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "%-44s", "the program's code")
	for _, x := range builds {
		fmt.Fprintf(&b, " %9.1f %6s", float64(x.total)/1e6, pct(x.total, ref.total))
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "%-44s", "the whole run (boot, system, program)")
	for _, x := range builds {
		fmt.Fprintf(&b, " %9.1f %6s", float64(x.all)/1e6, pct(x.all, ref.all))
	}
	b.WriteString("\n\n")
	type kv struct {
		k string
		v uint64
	}
	var l []kv
	for k, v := range ref.perFunc {
		l = append(l, kv{k, v})
	}
	sort.Slice(l, func(i, j int) bool { return l[i].v > l[j].v })
	for i, e := range l {
		if i == n {
			break
		}
		name := e.k
		if len(name) > 44 {
			name = "..." + name[len(name)-41:]
		}
		fmt.Fprintf(&b, "%-44s", name)
		for _, x := range builds {
			fmt.Fprintf(&b, " %9.2f %6s", float64(x.perFunc[e.k])/1e6, pct(x.perFunc[e.k], e.v))
		}
		b.WriteString("\n")
	}
	return b.String()
}
