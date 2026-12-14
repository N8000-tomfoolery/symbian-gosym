package main

import (
	"fmt"
	"time"

	"gosym/symbian"
)

func main() {
	fmt.Println("Hello from Go on the Nokia 5800!")
	symbian.Log("started")
	t0 := time.Now()
	time.Sleep(500 * time.Millisecond)
	fmt.Printf("slept %v, on phone: %v\n", time.Since(t0).Round(time.Millisecond), symbian.OnPhone)
}
