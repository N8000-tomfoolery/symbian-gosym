package main

import (
	"encoding/binary"
	"fmt"
	"sort"
	"strings"
	"unicode/utf16"

	"gosym/symbian/kdriver"
)

// romIndex: the code ranges of the XIP ROM's executables (from the ROM directory, which every process can read).
type romIndex struct{ files []romFile }

type romFile struct {
	name       string
	code, size uint32
}

func u32(a uint32) uint32 { return binary.LittleEndian.Uint32(kdriver.PeekROM(a, 4)) }

func loadROM(root uint32) *romIndex {
	r := &romIndex{}
	if root != 0 {
		r.walk(root, "", 0)
	}
	sort.Slice(r.files, func(i, j int) bool { return r.files[i].code < r.files[j].code })
	return r
}

// walk reads a TRomDir: TInt iSize, then TRomEntry {iSize, iAddressLin, iAtt, iNameLength, UTF-16 name}, each
// aligned to 4. Attribute 0x10: a directory; 0x80: an XIP image (iAddressLin is its TRomImageHeader: iCodeAddress at
// 0x14, iCodeSize at 0x1c).
func (r *romIndex) walk(dir uint32, path string, depth int) {
	if depth > 8 {
		return
	}
	size := u32(dir)
	if size == 0 || size > 1<<20 {
		return
	}
	b := kdriver.PeekROM(dir+4, int(size))
	for off := 0; off+10 <= len(b); {
		nl := int(b[off+9])
		if off+10+2*nl > len(b) {
			break
		}
		u := make([]uint16, nl)
		for i := range u {
			u[i] = binary.LittleEndian.Uint16(b[off+10+2*i:])
		}
		name := path + string(utf16.Decode(u))
		addr, att := binary.LittleEndian.Uint32(b[off+4:]), b[off+8]
		switch {
		case att&0x10 != 0:
			r.walk(addr, name+`\`, depth+1)
		case att&0x80 != 0:
			r.files = append(r.files, romFile{name, u32(addr + 0x14), u32(addr + 0x1c)})
		}
		off += (10 + 2*nl + 3) &^ 3
	}
}

// name: "sys\bin\euser.dll+0x1234" for an address in a ROM executable's code, else "".
func (r *romIndex) name(a uint32) string {
	i := sort.Search(len(r.files), func(i int) bool { return r.files[i].code > a }) - 1
	if i < 0 || a >= r.files[i].code+r.files[i].size {
		return ""
	}
	return fmt.Sprintf("%s+%#x", strings.ToLower(r.files[i].name), a-r.files[i].code)
}
