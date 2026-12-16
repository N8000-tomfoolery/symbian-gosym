//go:build !gosym_native

package main

func crash()    { panic("testcrash: crash") }
func crashROM() { panic("testcrash: crash") }
