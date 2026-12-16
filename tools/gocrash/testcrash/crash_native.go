//go:build gosym_native

package main

/*
void tc_crash(int v);
void tc_crash_rom(int v);
*/
import "C"

func crash()    { C.tc_crash(0x1234) }
func crashROM() { C.tc_crash_rom(0x5678) }
