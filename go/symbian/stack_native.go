//go:build gosym_native

package symbian

import _ "unsafe" // go:linkname

//go:linkname taskStackStats internal/task.StackStats
func taskStackStats() (size, max uintptr, live int)

// StackStats returns the goroutine stack size (stack_kb in gosym.toml), the deepest stack use of any goroutine so
// far (ended or live) and the number of live goroutines. It reads every live stack: call it now and then (for
// example at the end of a test run), not in a loop. README "Goroutine stacks".
func StackStats() (size, maxUsed, live int) {
	s, m, l := taskStackStats()
	return int(s), int(m), l
}
