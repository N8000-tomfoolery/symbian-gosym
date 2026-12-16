package main

import _ "unsafe" // go:linkname

// The goroutine stack use (gosym's TinyGo patch 11; this test always builds with gosym's patched TinyGo).
//
//go:linkname taskStackStats internal/task.StackStats
func taskStackStats() (size, max uintptr, live int)
