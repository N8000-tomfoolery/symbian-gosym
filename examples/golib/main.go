// golib: self-test of gosym's pure-Go Symbian packages, in one process: Publish & Subscribe (property), an IPC
// server and client (ipc) and metrics. Run: ./gosym run examples/golib (qembian, no network needed).
package main

import (
	"bytes"
	"fmt"
	"time"

	"gosym/symbian/ipc"
	"gosym/symbian/metrics"
	"gosym/symbian/property"
)

var failed int

func check(name string, ok bool, detail ...interface{}) {
	status := "ok  "
	if !ok {
		status = "FAIL"
		failed++
	}
	fmt.Printf("%s %-22s %v\n", status, name, fmt.Sprint(detail...))
}

func testProperty() {
	cat := property.Own()
	check("own category", cat == 0xe5800a96, fmt.Sprintf("0x%08x", cat))
	err := property.Define(cat, 0x10, property.Int, true)
	check("define int", err == nil, err)
	err = property.SetInt(cat, 0x10, 5800)
	v, err2 := property.GetInt(cat, 0x10)
	check("set/get int", err == nil && err2 == nil && v == 5800, v, err, err2)
	property.Define(cat, 0x11, property.Bytes, true)
	property.SetBytes(cat, 0x11, []byte("hello P&S"))
	b, err := property.GetBytes(cat, 0x11, 64)
	check("set/get bytes", err == nil && string(b) == "hello P&S", string(b), err)

	w, err := property.Watch(cat, 0x10)
	check("watch", err == nil, err)
	if err != nil {
		return
	}
	go func() {
		time.Sleep(200 * time.Millisecond)
		property.SetInt(cat, 0x10, 5801)
	}()
	t := time.Now()
	err = w.Wait(time.Now().Add(5 * time.Second))
	v, _ = property.GetInt(cat, 0x10)
	check("watch wakes", err == nil && v == 5801, fmt.Sprintf("value %d after %v", v, time.Since(t).Round(time.Millisecond)), err)
	err = w.Wait(time.Now().Add(300 * time.Millisecond))
	check("watch deadline", err != nil, err)
	w.Close()
}

// The test server: 1 echo (arg0 in -> arg1 out, completes with the length), 2 add (int0 + int1),
// 3 late (completes after int0 ms), anything else KErrNotSupported.
func server(s *ipc.Server) {
	for ev := range s.Events() {
		if ev.Kind != ipc.Request {
			continue
		}
		m := ev.Msg
		switch m.Function {
		case 1:
			b, err := m.Read(0)
			if err != nil {
				m.Complete(ipc.KErrArgument)
				continue
			}
			m.Write(1, bytes.ToUpper(b))
			m.Complete(len(b))
		case 2:
			m.Complete(m.Int(0) + m.Int(1))
		case 3:
			go func(m *ipc.Message) {
				time.Sleep(time.Duration(m.Int(0)) * time.Millisecond)
				m.Complete(42)
			}(m)
		default:
			m.Complete(-5)
		}
	}
}

func testIPC() {
	s, err := ipc.Serve("golibtest")
	check("serve", err == nil, err)
	if err != nil {
		return
	}
	go server(s)
	_, err = ipc.Serve("golibtest")
	check("serve twice", err != nil, err)

	c, err := ipc.Connect("golibtest", ipc.Version{Major: 1}, 4)
	check("connect", err == nil, err)
	if err != nil {
		return
	}
	r, err := c.Call(2, ipc.Int(2), ipc.Int(3))
	check("call add", err == nil && r.Code == 5, r.Code, err)

	out := make([]byte, 64)
	r, err = c.Call(1, ipc.In([]byte("hello ipc")), ipc.Out(out))
	check("call echo", err == nil && r.Code == 9 && string(out[:r.Len[1]]) == "HELLO IPC", string(out[:r.Len[1]]), err)

	t := time.Now()
	ticks := 0
	done := make(chan bool)
	go func() { // runs while the client waits: the wait must not block the program
		for {
			select {
			case <-done:
				return
			default:
				ticks++
				time.Sleep(10 * time.Millisecond)
			}
		}
	}()
	r, err = c.Call(3, ipc.Int(300))
	close(done)
	check("call late", err == nil && r.Code == 42 && ticks >= 10, fmt.Sprintf("%v, other goroutine ran %d times",
		time.Since(t).Round(time.Millisecond), ticks), err)

	r, err = c.Call(9)
	check("call unknown", err != nil, err)
	c.Close()

	_, err = ipc.Connect("nosuchserver", ipc.Version{Major: 1}, -1)
	check("connect missing", err != nil, err)
}

func testMetrics() {
	tests := metrics.Counter("selftest_checks")
	tests.Add(3)
	err := metrics.Publish()
	check("metrics publish", err == nil, err)
	cat := property.Own()
	n, _ := property.GetInt(cat, 0xFF)
	var js []byte
	for i := 0; i < n; i++ {
		b, _ := property.GetBytes(cat, uint32(0x100+i), 512)
		js = append(js, b...)
	}
	check("metrics json", bytes.Contains(js, []byte(`"selftest_checks":3`)), fmt.Sprintf("%d chunk(s): %s", n, js))
	v, err := property.GetInt(cat, 2) // heap_alloc
	check("metrics int key", err == nil && v > 0, "heap_alloc ", v, err)
}

func main() {
	testProperty()
	testIPC()
	testMetrics()
	fmt.Printf("golib: %d failed\n", failed)
}
