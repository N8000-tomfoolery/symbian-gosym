//go:build !gosym_native

package main

func startProgram(exe, args string) int { return -5 }
func programRunning() bool              { return false }
