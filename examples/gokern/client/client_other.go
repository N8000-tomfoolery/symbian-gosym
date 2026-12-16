//go:build !gosym_native

package main

func open(name string) int                             { return -5 }
func call(fn int, in []byte, outMax int) (int, []byte) { return -5, nil }
