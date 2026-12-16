//go:build gosym_native

package main

/*
int ht_free_kb(void);
*/
import "C"

func freeKB() int { return int(C.ht_free_kb()) }
