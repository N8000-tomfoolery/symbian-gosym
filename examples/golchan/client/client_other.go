//go:build !gosym_native

package main

func run() (int, string) { return -5, "no Symbian here\n" }
