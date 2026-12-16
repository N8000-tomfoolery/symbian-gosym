//go:build !gosym_native

package main

func createProcess(path, args string) (int, int, int) { return 0, 0, -5 }
func resumeProcess()                                  {}
func killProcess()                                    {}
func processID() int                                  { return 0 }
func processExited() (bool, int, int)                 { return true, 0, 0 }
func memInfo() (uint32, uint32, uint32, int)          { return 0, 0, 0, -5 }
