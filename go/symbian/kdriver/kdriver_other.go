//go:build !gosym_native || gosym_kernel

package kdriver

import "time"

// Not on the phone (PC builds) or inside the kernel: no drivers to call.
func open(name string) int                                   { return -5 }
func closeCh(h int)                                          {}
func call(h, fn int, in []byte, outMax int) ([]byte, int)    { return nil, -5 }
func hal(group, fn int, in []byte, outMax int) ([]byte, int) { return nil, -5 }
func romRoot() uint32                                        { return 0 }
func romHeader() uint32                                      { return 0 }
func peek(addr uint32, n int) []byte                         { return make([]byte, n) }

// No logical channels either.
const pending = -1000000

func loadPDD(file string) int                                    { return -5 }
func loadLDD(file string) int                                    { return -5 }
func create(device string, v Version, unit int, info []byte) int { return -5 }
func control(h, fn int, a1, a2 uint32) int                       { return -5 }
func request(h, reqNo int, a1, a2 uint32) int                    { return -5 }
func cancel(h int, mask uint32)                                  {}
func closeLogical(h int)                                         {}
func reqWait(id int, deadline time.Time) (int, error)            { return -5, nil }
func reqPoll(id int) int                                         { return -5 }
func reqRelease(id int)                                          {}
