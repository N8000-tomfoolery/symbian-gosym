// gosyslog prints system events as log lines for a while: thread exits of the whole phone, Connection Monitor
// events, changes of some Publish & Subscribe system keys, and the files under C:\Logs.
//
//	gosyslog [SECONDS] [net | iap=N]     (default 30; "net": open a TCP connection to make connection events)
package main

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"gosym/symbian" // also registers the Symbian network for net
	"gosym/symbian/connmon"
	"gosym/symbian/proc"
	"gosym/symbian/property"
)

const uidSystemCategory = 0x101f75b6 // KUidSystemCategory (sacls.h)

var keys = []struct {
	name string
	key  uint32
}{
	{"phone power", 0x100052c5}, {"SIM status", 0x100052c6}, {"network status", 0x100052c7},
	{"network strength", 0x100052c8}, {"charger", 0x100052c9}, {"battery", 0x100052ca},
	{"profile", 0x100052d2}, {"software install", 0x102047b7},
}

var start = time.Now()

func logf(src, f string, a ...any) {
	fmt.Printf("%8.3f %-6s %s\n", time.Since(start).Seconds(), src, fmt.Sprintf(f, a...))
}

func main() {
	secs, doNet := 30, false
	for _, a := range os.Args[1:] {
		if a == "net" {
			doNet = true
		} else if strings.HasPrefix(a, "iap=") {
			n, _ := strconv.Atoi(a[4:])
			symbian.SetIAP(n)
			doNet = true
		} else if n, err := strconv.Atoi(a); err == nil {
			secs = n
		}
	}
	end := start.Add(time.Duration(secs) * time.Second)
	done := make(chan string, 8)

	listLogs("C:/Logs")
	listLogs("C:/Data") // a directory that exists on every phone: checks the listing itself

	go func() { // thread exits
		w, err := proc.WatchExits()
		if err != nil {
			logf("exit", "watch: %v", err)
			done <- "exit"
			return
		}
		defer w.Close()
		n := 0
		for {
			e, err := w.Next(end)
			if err != nil {
				if !time.Now().Before(end) {
					break
				}
				logf("exit", "error: %v", err)
				continue
			}
			n++
			mark := ""
			if e.Abnormal() {
				mark = " !"
			}
			logf("exit", "%s (sid %08x)%s", e, e.SID, mark)
		}
		logf("exit", "%d exits seen", n)
		done <- "exit"
	}()

	go func() { // Connection Monitor
		m, err := connmon.Open()
		if err != nil {
			logf("conn", "open: %v", err)
			done <- "conn"
			return
		}
		defer m.Close()
		if cs, err := m.Connections(); err != nil {
			logf("conn", "list: %v", err)
		} else {
			logf("conn", "%d open connection(s)", len(cs))
			for _, c := range cs {
				logf("conn", "%+v", m.Info(c.ID))
			}
		}
		if r, err := m.Int(connmon.BearerIdGSM, 0, connmon.AttrNetworkRegistration); err == nil {
			logf("conn", "network registration %s", connmon.Registration(r))
		} else {
			logf("conn", "network registration: %v", err)
		}
		for _, a := range []uint32{connmon.AttrSignalStrengthThreshold, connmon.AttrBearerAvailabilityThreshold} {
			if err := m.SetUint(connmon.BearerIdGSM, 0, a, 1); err != nil {
				logf("conn", "threshold %d: %v", a, err)
			}
		}
		if err := m.Watch(); err != nil {
			logf("conn", "watch: %v", err)
			done <- "conn"
			return
		}
		n := 0
		for {
			ev, err := m.Next(end)
			if err != nil {
				break
			}
			n++
			logf("conn", "%s", ev)
			if ev.Type == connmon.CreateConnection {
				logf("conn", "%+v", m.Info(ev.Conn))
			}
		}
		logf("conn", "%d events, %d dropped", n, m.Dropped())
		done <- "conn"
	}()

	for _, k := range keys { // P&S system keys
		k := k
		go func() {
			v, err := property.GetInt(uidSystemCategory, k.key)
			if err != nil {
				logf("ps", "%s: %v", k.name, err)
				done <- "ps"
				return
			}
			logf("ps", "%s = %d", k.name, v)
			w, err := property.Watch(uidSystemCategory, k.key)
			if err != nil {
				logf("ps", "%s watch: %v", k.name, err)
				done <- "ps"
				return
			}
			defer w.Close()
			for w.Wait(end) == nil {
				if v, err := property.GetInt(uidSystemCategory, k.key); err == nil {
					logf("ps", "%s = %d", k.name, v)
				}
			}
			done <- "ps"
		}()
	}

	if doNet {
		go func() {
			time.Sleep(3 * time.Second)
			c, err := net.DialTimeout("tcp", "10.0.3.2:9", 10*time.Second)
			if err != nil {
				logf("net", "dial: %v", err)
				return
			}
			logf("net", "connected %s", c.RemoteAddr())
			time.Sleep(3 * time.Second)
			c.Close()
			logf("net", "closed")
		}()
	}

	for i := 0; i < 2+len(keys); i++ {
		<-done
	}
	logf("main", "end")
}

func listLogs(dir string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		logf("logs", "%s: %v", dir, err)
		return
	}
	logf("logs", "%s: %d entries", dir, len(ents))
	for _, e := range ents {
		if e.IsDir() {
			sub, _ := os.ReadDir(dir + "/" + e.Name())
			logf("logs", "  %s/ (%d files)", e.Name(), len(sub))
			for _, s := range sub {
				if info, err := s.Info(); err == nil {
					logf("logs", "    %s %d bytes", s.Name(), info.Size())
				}
			}
		} else {
			logf("logs", "  %s", e.Name())
		}
	}
}
