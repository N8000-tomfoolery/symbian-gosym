package symbian

import "strings"

// The toolchain that built this program. gosym sets these at link time (-ldflags -X, native backend); they are
// empty in other builds.
var (
	GoVersion     string // Go version of the standard library, e.g. "go1.25.14"
	TinyGoVersion string // e.g. "0.41.1"
	LLVMVersion   string // e.g. "20.1.8"
	GosymVersion  string // gosym commit, e.g. "fd55bca" ("-dirty" with uncommitted changes)
)

// Toolchain describes the toolchain in a compact form, e.g. "go1.25.14; tinygo 0.41.1; llvm 20.1.8; gosym fd55bca"
// (empty parts left out).
func Toolchain() string {
	var p []string
	if GoVersion != "" {
		p = append(p, GoVersion)
	}
	if TinyGoVersion != "" {
		p = append(p, "tinygo "+TinyGoVersion)
	}
	if LLVMVersion != "" {
		p = append(p, "llvm "+LLVMVersion)
	}
	if GosymVersion != "" {
		p = append(p, "gosym "+GosymVersion)
	}
	return strings.Join(p, "; ")
}
