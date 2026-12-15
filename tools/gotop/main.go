// gotop shows the gosym programs that run on the phone: process, CPU use of the Go thread, threads, code and data
// size, and the numbers each one publishes with gosym/symbian/metrics (heap, goroutines, own counters).
//
// It is an S60 app (ui = true): a list of the programs, refreshed every 2 s; open one for its details.
package main

import (
	"time"

	"gosym/symbian"
	"gosym/symbian/ui"
)

const every = 2 * time.Second

func main() {
	var s sampler
	if err := ui.Run(func(app *ui.App) error { return run(app, &s, every) }); err != nil {
		symbian.Log("gotop: " + err.Error())
	}
}
