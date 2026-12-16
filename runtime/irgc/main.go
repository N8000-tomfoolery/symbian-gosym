// irgc: puts the table gosym_nogc into a gosym program's LLVM IR (gosym, go_to_native): the writable Go globals of
// at least 256 bytes whose type cannot hold a pointer (integers, floats, arrays and structs of them, named struct
// types followed to the end; no ptr, no opaque type), as (address, size). The GC skips them when it scans the
// globals (tinygo-patches.sh patch 12): a crypto table is not scanned word by word in every collection. Go's own GC is
// precise for globals too, so a pointer kept only in such a global (as uintptr or bytes) does not keep an object
// alive there either. The runtime declares gosym_nogc and gosym_nogc_n as external globals; irgc replaces those
// declarations with the definitions.
//
//	go run irgc/main.go [-off] FILE.ll       -off: an empty table (the GC scans all globals)
package main

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"strings"
)

const minSize = 256

var (
	global  = regexp.MustCompile(`^(@(?:"[^"]+"|[-a-zA-Z$._0-9]+)) = ((?:[a-z_]+ )*)global (.*)$`)
	typedef = regexp.MustCompile(`^(%(?:"[^"]+"|[-a-zA-Z$._0-9]+)) = type (.*)$`)
	ours    = regexp.MustCompile(`^@gosym_nogc(_n)? = external `)
)

// parser reads one LLVM type from the start of s: its size in bytes (without padding: a lower bound, used only to
// keep small globals out) and whether it is free of pointers (named types followed; unknown, opaque or recursive
// ones count as pointers).
type parser struct {
	defs map[string]string // named type -> its body
	memo map[string]info
}

type info struct {
	size   int
	noPtrs bool
}

var intType = regexp.MustCompile(`^i([0-9]+)`)

func (p *parser) parse(s string, depth int) (info, string) {
	bad := info{0, false}
	if depth > 64 || s == "" {
		return bad, ""
	}
	switch {
	case s[0] == '[' || s[0] == '<':
		closer := byte(']')
		if s[0] == '<' {
			closer = '>'
		}
		var n int
		var rest string
		if _, err := fmt.Sscanf(s[1:], "%d", &n); err != nil {
			return bad, ""
		}
		i := strings.Index(s, " x ")
		if i < 0 {
			return bad, ""
		}
		el, rest := p.parse(s[i+3:], depth+1)
		if rest == "" || rest[0] != closer {
			return bad, ""
		}
		return info{n * el.size, el.noPtrs}, rest[1:]
	case s[0] == '{':
		r := strings.TrimLeft(s[1:], " ")
		out := info{0, true}
		for {
			if r != "" && r[0] == '}' {
				return out, r[1:]
			}
			f, rest := p.parse(r, depth+1)
			out.size += f.size
			out.noPtrs = out.noPtrs && f.noPtrs
			r = strings.TrimLeft(rest, " ")
			if r != "" && r[0] == ',' {
				r = strings.TrimLeft(r[1:], " ")
				continue
			}
			if r == "" || r[0] != '}' {
				return bad, ""
			}
		}
	case s[0] == '%':
		name := s
		if strings.HasPrefix(s, `%"`) {
			j := strings.IndexByte(s[2:], '"')
			if j < 0 {
				return bad, ""
			}
			name = s[:j+3]
		} else if m := regexp.MustCompile(`^%[-a-zA-Z$._0-9]+`).FindString(s); m != "" {
			name = m
		}
		rest := s[len(name):]
		if v, ok := p.memo[name]; ok {
			return v, rest
		}
		p.memo[name] = bad // recursion counts as a pointer
		body, ok := p.defs[name]
		if !ok || strings.HasPrefix(body, "opaque") {
			return bad, rest
		}
		v, _ := p.parse(body, depth+1)
		p.memo[name] = v
		return v, rest
	case strings.HasPrefix(s, "ptr"):
		return info{4, false}, s[3:]
	case strings.HasPrefix(s, "double"):
		return info{8, true}, s[6:]
	case strings.HasPrefix(s, "float"):
		return info{4, true}, s[5:]
	}
	if m := intType.FindStringSubmatch(s); m != nil {
		var bits int
		fmt.Sscanf(m[1], "%d", &bits)
		return info{(bits + 7) / 8, true}, s[len(m[0]):]
	}
	return bad, ""
}

func main() {
	off := len(os.Args) == 3 && os.Args[1] == "-off"
	path := os.Args[len(os.Args)-1]
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "irgc:", err)
		os.Exit(1)
	}
	p := &parser{defs: map[string]string{}, memo: map[string]info{}}
	var entries []string
	var out strings.Builder
	out.Grow(len(data) + 64*1024)
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	sc.Buffer(make([]byte, 1<<20), 256<<20)
	declared := 0
	for sc.Scan() {
		line := sc.Text()
		if ours.MatchString(line) {
			declared++
			continue // replaced by the definitions below
		}
		out.WriteString(line)
		out.WriteByte('\n')
		if m := typedef.FindStringSubmatch(line); m != nil {
			p.defs[m[1]] = m[2]
			continue
		}
		if off {
			continue
		}
		m := global.FindStringSubmatch(line)
		if m == nil || strings.Contains(m[2], "external") {
			continue
		}
		ty, rest := p.parse(m[3], 0)
		if rest == "" || ty.size < minSize {
			continue
		}
		t := strings.TrimSpace(m[3][:len(m[3])-len(rest)])
		if ty.noPtrs {
			entries = append(entries, fmt.Sprintf("{ ptr, i32 } { ptr %s, i32 ptrtoint (ptr getelementptr (%s, ptr null, i32 1) to i32) }", m[1], t))
			continue
		}
		// A literal struct with pointers somewhere (a table next to a sync.Once): its large pointer-free fields, each
		// at its own address (a constant GEP: LLVM computes the offset).
		if t[0] != '{' {
			continue
		}
		r := strings.TrimLeft(t[1:], " ")
		for k := 0; r != "" && r[0] != '}'; k++ {
			f, frest := p.parse(r, 0)
			if frest == "" {
				break
			}
			ft := strings.TrimSpace(r[:len(r)-len(frest)])
			if f.noPtrs && f.size >= minSize {
				entries = append(entries, fmt.Sprintf("{ ptr, i32 } { ptr getelementptr inbounds (%s, ptr %s, i32 0, i32 %d), i32 ptrtoint (ptr getelementptr (%s, ptr null, i32 1) to i32) }", t, m[1], k, ft))
			}
			r = strings.TrimLeft(frest, " ")
			if r != "" && r[0] == ',' {
				r = strings.TrimLeft(r[1:], " ")
			}
		}
	}
	if err := sc.Err(); err != nil {
		fmt.Fprintln(os.Stderr, "irgc:", err)
		os.Exit(1)
	}
	fmt.Fprintf(&out, "\n; gosym irgc: pointer-free globals the GC skips\n@gosym_nogc = constant [%d x { ptr, i32 }] [%s]\n@gosym_nogc_n = constant i32 %d\n",
		len(entries), strings.Join(entries, ", "), len(entries))
	if err := os.WriteFile(path, []byte(out.String()), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "irgc:", err)
		os.Exit(1)
	}
	if declared != 2 {
		fmt.Fprintf(os.Stderr, "irgc: warning: %d of the 2 runtime declarations found\n", declared)
	}
	fmt.Fprintf(os.Stderr, "irgc: %d pointer-free globals for the GC to skip\n", len(entries))
}
