// goidle: the CPU time that a gosym program uses while it only waits, per kind of wait. On a phone, CPU time while
// idle is battery: a program that wakes up every few milliseconds keeps the CPU out of its sleep states.
//
//	goidle [HOST]     HOST: a TCP echo server for the socket case (default 10.0.3.2:8086, qembian's address of the
//	                  PC, with examples/gonet/test-servers.sh)
//
// Each case waits for `span` and prints the wakeups of the Go thread (returns from kernel waits; symbian.Wakeups)
// per second, and the CPU time of the thread where the kernel counts it (gosym/symbian/proc; qembian does not).
package main

import (
	"fmt"
	"net"
	"os"
	"time"

	"gosym/symbian"
	"gosym/symbian/ipc"
	"gosym/symbian/proc"
	"gosym/symbian/property"
)

const span = 20 * time.Second

func cpu() time.Duration {
	list, err := proc.List()
	if err != nil {
		return -1
	}
	for _, p := range list {
		if p.Self {
			return p.CPU
		}
	}
	return -1
}

func measure(name string, wait func()) {
	c0, w0, t0 := cpu(), symbian.Wakeups(), time.Now()
	wait()
	c1, w1, t1 := cpu(), symbian.Wakeups(), time.Now()
	wall := t1.Sub(t0)
	line := fmt.Sprintf("%-18s %6.1f wakeups/s", name, float64(w1-w0)/wall.Seconds())
	if c0 >= 0 && c1 >= 0 {
		line += fmt.Sprintf(", CPU %.2f %%", 100*(c1-c0).Seconds()/wall.Seconds())
	}
	fmt.Println(line)
}

func main() {
	host := "10.0.3.2:8086"
	if len(os.Args) > 1 {
		host = os.Args[1]
	}
	fmt.Printf("goidle: %v per case\n", span)

	measure("time.Sleep", func() { time.Sleep(span) })

	// A property that nobody changes: the wait is a pending Symbian request.
	cat := property.Own()
	property.Define(cat, 1, property.Int, true)
	if w, err := property.Watch(cat, 1); err == nil {
		measure("property wait", func() { w.Wait(time.Now().Add(span)) })
		w.Close()
	}

	// An IPC server without clients (its event pump).
	if _, err := ipc.Serve("goidle"); err == nil {
		measure("ipc server idle", func() { time.Sleep(span) })
	}

	// A TCP read on a connection that stays silent (as an idle HTTP keep-alive connection).
	if _, err := symbian.NetUp(); err == nil {
		if c, err := net.Dial("tcp", host); err == nil {
			measure("tcp read idle", func() {
				c.SetReadDeadline(time.Now().Add(span))
				buf := make([]byte, 16)
				c.Read(buf)
			})
			c.Close()
		} else {
			fmt.Println("tcp: ", err)
		}
	}

	// Two goroutines in a pending property wait at the same time.
	if w1, err := property.Watch(cat, 1); err == nil {
		w2, _ := property.Watch(cat, 1)
		measure("2 property waits", func() {
			done := make(chan bool)
			go func() { w2.Wait(time.Now().Add(span)); done <- true }()
			w1.Wait(time.Now().Add(span))
			<-done
		})
	}
	// Timer accuracy while a goroutine waits for an event (the scheduler then sleeps in the event wait).
	if w, err := property.Watch(cat, 1); err == nil {
		stop := make(chan struct{})
		go func() { w.Wait(time.Now().Add(time.Minute)); close(stop) }()
		time.Sleep(10 * time.Millisecond)
		for _, d := range []time.Duration{time.Millisecond, 10 * time.Millisecond, 50 * time.Millisecond} {
			t0 := time.Now()
			for i := 0; i < 10; i++ {
				time.Sleep(d)
			}
			fmt.Printf("sleep %-5v x10      %5.1f ms each (while an event wait runs)\n", d,
				float64(time.Since(t0).Microseconds())/10000)
		}
		w.Close()
	}
	fmt.Println("done")
}
