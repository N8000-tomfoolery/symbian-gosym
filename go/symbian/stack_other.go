//go:build !gosym_native

package symbian

// StackStats: on the phone the goroutine stack size, the deepest use and the live goroutines (stack_native.go);
// elsewhere zeros.
func StackStats() (size, maxUsed, live int) { return 0, 0, 0 }
