//go:build !gosym_native || gosym_kernel

package kdriver

// Not on the phone (PC builds) or inside the kernel: no drivers to call.
func open(name string) int                                   { return -5 }
func closeCh(h int)                                          {}
func call(h, fn int, in []byte, outMax int) ([]byte, int)    { return nil, -5 }
func hal(group, fn int, in []byte, outMax int) ([]byte, int) { return nil, -5 }
func romRoot() uint32                                        { return 0 }
func romHeader() uint32                                      { return 0 }
func peek(addr uint32, n int) []byte                         { return make([]byte, n) }
