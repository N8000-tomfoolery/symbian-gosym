// Package kdriver is the user side of gosym kernel drivers (gosym.toml kind = "ldd" or "kext"; README "Kernel
// drivers"): it opens a driver's channel by name and calls its functions, or calls the functions of a HAL group that
// a driver serves. The other side is package gosym/symbian/kernel in the driver.
package kdriver

import "strconv"

// Error is a Symbian error code returned by a driver call (or by the kernel before Go saw it, e.g. -46
// KErrPermissionDenied from kernel.Require, -13 KErrDied when the driver's Go program has ended).
type Error int

func (e Error) Error() string { return "symbian error " + strconv.Itoa(int(e)) }

// Channel is an open channel to a driver.
type Channel struct{ h int }

// Open loads the driver NAME.ldd (from \sys\bin) if needed and opens a channel to it.
func Open(name string) (*Channel, error) {
	h := open(name)
	if h < 0 {
		return nil, Error(h)
	}
	return &Channel{h}, nil
}

// Call calls function fn (0 or more) with input in; the reply is at most outMax bytes. A negative result is an
// Error; a positive one is returned as the int.
func (c *Channel) Call(fn int, in []byte, outMax int) ([]byte, int, error) {
	out, r := call(c.h, fn, in, outMax)
	if r < 0 {
		return out, r, Error(r)
	}
	return out, r, nil
}

// Close closes the channel (the driver stays loaded).
func (c *Channel) Close() { closeCh(c.h) }

// HAL calls function fn of a HAL group that a driver serves (kernel.ServeHAL).
func HAL(group, fn int, in []byte, outMax int) ([]byte, int, error) {
	out, r := hal(group, fn, in, outMax)
	if r < 0 {
		return out, r, Error(r)
	}
	return out, r, nil
}

// ROMRootDirectory is the address of the XIP ROM's root directory (UserSvr::RomRootDirectoryAddress).
func ROMRootDirectory() uint32 { return romRoot() }

// ROMHeader is the address of the XIP ROM's TRomHeader (UserSvr::RomHeaderAddress).
func ROMHeader() uint32 { return romHeader() }

// PeekROM reads n bytes of the XIP ROM (or other memory this process can read) at addr.
func PeekROM(addr uint32, n int) []byte { return peek(addr, n) }
