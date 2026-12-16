// goprof: a sampling profiler for the whole phone, on goprof.ldd (driver/).
//
//	goprof [-t SECONDS] [-p TICKS] [-o FILE] [PROGRAM [ARGS...]]
//
// It samples the interrupted pc and thread every TICKS nanokernel ticks (default 1) for SECONDS (default 10), or,
// with PROGRAM, from the program's start until it ends (at most SECONDS, default 60 then). It writes the profile to
// FILE (default E:\goprof\prof-TICKS.txt) and prints the samples per code segment and per thread. The PC report
// (report/) names Go and C functions from a program's ELF.
package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "gosym/symbian"
	"gosym/symbian/kdriver"
)

func main() {
	secs, period, out := 0, 1, ""
	a := os.Args[1:]
	for len(a) >= 2 && strings.HasPrefix(a[0], "-") {
		v, _ := strconv.Atoi(a[1])
		switch a[0] {
		case "-t":
			secs = v
		case "-p":
			period = v
		case "-o":
			out = a[1]
		}
		a = a[2:]
	}
	if secs == 0 {
		secs = 10
		if len(a) > 0 {
			secs = 60
		}
	}
	ch, err := kdriver.Open("goprof")
	if err != nil {
		fmt.Println("goprof: open goprof.ldd:", err)
		os.Exit(1)
	}
	defer ch.Close()
	in := make([]byte, 4)
	binary.LittleEndian.PutUint32(in, uint32(period))
	if _, _, err := ch.Call(0, in, 0); err != nil {
		fmt.Println("goprof: start:", err)
		os.Exit(1)
	}
	end := time.Now().Add(time.Duration(secs) * time.Second)
	if len(a) > 0 {
		if r := startProgram(a[0], strings.Join(a[1:], " ")); r != 0 {
			fmt.Println("goprof: start", a[0], r)
			ch.Call(1, nil, 0)
			os.Exit(1)
		}
		fmt.Printf("goprof: profiling %s (at most %d s)\n", a[0], secs)
		for programRunning() && time.Now().Before(end) {
			time.Sleep(100 * time.Millisecond)
		}
	} else {
		fmt.Printf("goprof: profiling the phone for %d s\n", secs)
		time.Sleep(time.Until(end))
	}
	if _, _, err := ch.Call(1, nil, 0); err != nil {
		fmt.Println("goprof: stop:", err)
		os.Exit(1)
	}
	var text []byte
	for {
		binary.LittleEndian.PutUint32(in, uint32(len(text)))
		part, _, err := ch.Call(2, in, 4096)
		if err != nil {
			fmt.Println("goprof: read:", err)
			os.Exit(1)
		}
		if len(part) == 0 {
			break
		}
		text = append(text, part...)
	}
	// the XIP ROM's executables, for code without a code segment record (the kernel, extensions)
	rom := loadROM(kdriver.ROMRootDirectory())
	var b strings.Builder
	b.Write(text)
	for _, f := range rom.files {
		fmt.Fprintf(&b, "rom %08x %x %s\n", f.code, f.size, strings.ToLower(f.name))
	}
	if out == "" {
		out = fmt.Sprintf(`e:\goprof\prof-%d.txt`, time.Now().UnixMilli()%100000000)
	}
	if i := strings.LastIndex(out, `\`); i > 2 {
		os.MkdirAll(out[:i], 0o755)
	}
	if err := os.WriteFile(out, []byte(b.String()), 0o644); err != nil {
		fmt.Println("goprof: write:", err)
	} else {
		fmt.Println("goprof: wrote", out)
	}
	summary(b.String())
}

// summary prints the header and the samples per code segment and per thread.
func summary(text string) {
	type rng struct {
		base, size uint32
		name       string
	}
	var ranges []rng
	threads := map[string]string{}
	perSeg, perThread := map[string]int{}, map[string]int{}
	total := 0
	var samples [][3]string
	for _, l := range strings.Split(text, "\n") {
		f := strings.Fields(l)
		switch {
		case len(f) >= 4 && (f[0] == "seg" || f[0] == "rom"):
			b, _ := strconv.ParseUint(f[1], 16, 32)
			s, _ := strconv.ParseUint(f[2], 16, 32)
			ranges = append(ranges, rng{uint32(b), uint32(s), strings.Join(f[3:], " ")})
		case len(f) >= 3 && f[0] == "thread":
			threads[f[1]] = strings.Join(f[2:], " ")
		case len(f) == 4 && f[0] == "s":
			samples = append(samples, [3]string{f[1], f[2], f[3]})
		case len(f) > 0 && (f[0] == "samples" || f[0] == "modes" || f[0] == "seconds"):
			fmt.Println("goprof:", l)
		}
	}
	sort.Slice(ranges, func(i, j int) bool { return ranges[i].base < ranges[j].base })
	for _, s := range samples {
		pc, _ := strconv.ParseUint(s[0], 16, 32)
		n, _ := strconv.Atoi(s[2])
		total += n
		name := "?"
		i := sort.Search(len(ranges), func(i int) bool { return ranges[i].base > uint32(pc) }) - 1
		if i >= 0 && uint32(pc) < ranges[i].base+ranges[i].size {
			name = ranges[i].name
		}
		perSeg[name] += n
		perThread[threads[s[1]]] += n
	}
	top := func(title string, m map[string]int) {
		type kv struct {
			k string
			v int
		}
		var l []kv
		for k, v := range m {
			l = append(l, kv{k, v})
		}
		sort.Slice(l, func(i, j int) bool { return l[i].v > l[j].v })
		fmt.Println("goprof:", title)
		for i, e := range l {
			if i == 12 {
				break
			}
			fmt.Printf("goprof: %6.2f%% %s\n", 100*float64(e.v)/float64(max(total, 1)), e.k)
		}
	}
	top("code", perSeg)
	top("threads", perThread)
}
