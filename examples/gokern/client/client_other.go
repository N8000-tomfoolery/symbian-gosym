//go:build !gosym_native

package main

func open(name string) int                             { return -5 }
func call(fn int, in []byte, outMax int) (int, []byte) { return -5, nil }

func hal(group, fn int, in []byte, outMax int) (int, []byte) { return -5, nil }
func romHeader() uint32                                      { return 0 }
func peek(addr uint32, n int) []byte                         { return make([]byte, n) }
