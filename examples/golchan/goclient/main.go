// golchang: the golchan driver's checks from Go, with kdriver.LogicalChannel (RBusLogicalChannel): DoCreate,
// DoControl with words and descriptors, DoRequest with Request.Wait (other goroutines run meanwhile), DoCancel, Close.
package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"strings"
	"time"

	"gosym/symbian/kdriver"
)

var fails int

func check(name string, got, want int, extra ...string) {
	s := "ok"
	if got != want {
		s = "FAIL"
		fails++
	}
	x := ""
	if len(extra) > 0 {
		x = extra[0]
	}
	fmt.Printf("%s: %d (want %d) %s %s\n", name, got, want, x, s)
}

func code(err error) int {
	if err == nil {
		return 0
	}
	if e, ok := err.(kdriver.Error); ok {
		return int(e)
	}
	return -2
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

var ver = kdriver.Version{Major: 2, Minor: 1, Build: 0}

func main() {
	check("load", code(kdriver.LoadLogicalDevice("golchan")), 0)
	_, err := kdriver.Create("GoLChan", kdriver.Version{Major: 3}, 0, nil)
	check("open, version 3.0.0", code(err), kdriver.KErrNotSupported)
	_, err = kdriver.Create("GoLChan", ver, 1, nil)
	check("open, refused unit 1", code(err), -21)
	ch, err := kdriver.Create("GoLChan", ver, 0, []byte("hello-info"))
	check("open GoLChan unit 0 with info", code(err), 0)
	if err != nil {
		os.Exit(1)
	}
	ch2, err := kdriver.Create("GoLChan.Two", ver, 0, nil)
	check("open GoLChan.Two", code(err), 0)

	r, _ := ch2.DoControl(5, nil, nil)
	check("who, device 1", r, 1000)
	r, _ = ch.DoControl(5, nil, nil)
	check("who, device 0 with info", r, 10)
	r, _ = ch.DoControl(1, kdriver.Word(41), nil)
	check("control inc 41", r, 42)

	out := kdriver.DesBuf(make([]byte, 0, 16))
	_, err = ch.DoControl(0, kdriver.Des([]byte("abc")), out)
	check("echo (Des, DesBuf)", code(err), 0, string(out.Bytes()))
	check("echo text", b2i(string(out.Bytes()) == "ABC"), 1)

	pair := make([]byte, 8)
	binary.LittleEndian.PutUint32(pair, 7)
	binary.LittleEndian.PutUint32(pair[4:], 35)
	sum := make([]byte, 4)
	_, err = ch.DoControl(2, kdriver.Mem(pair), kdriver.Mem(sum))
	check("sum (Mem)", code(err), 0)
	check("sum", int(binary.LittleEndian.Uint32(sum)), 42)
	_, err = ch.DoControl(3, kdriver.Word(0xC8000000), nil)
	check("raw read of a kernel address", code(err), kdriver.KErrBadDescriptor)
	r, _ = ch.DoControl(4, kdriver.DesBuf(append(make([]byte, 0, 20), "12345"...)), nil)
	check("DesLength, DesMaxLength", r, 5*65536+20)
	short := kdriver.DesBuf(make([]byte, 0, 8))
	_, err = ch.DoControl(7, nil, short)
	check("DesWrite, KTruncateToMaxLength", code(err), 0, string(short.Bytes()))
	_, err = ch.DoControl(8, nil, short)
	check("DesWrite past the maximum", code(err), kdriver.KErrOverflow)
	_, err = ch.DoControl(6, nil, nil)
	check("control needs TCB", code(err), kdriver.KErrPermission)

	// A request that waits 150 ms: a goroutine counts meanwhile (the Go thread is not blocked).
	ticks := 0
	stop := make(chan bool)
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
				ticks++
				time.Sleep(10 * time.Millisecond)
			}
		}
	}()
	d1 := kdriver.DesBuf(make([]byte, 0, 32))
	t0 := time.Now()
	req, err := ch.DoRequest(0, kdriver.Word(150), d1)
	check("request timer 150 ms started", code(err), 0)
	res, err := req.Wait(time.Time{})
	el := time.Since(t0)
	close(stop)
	check("request timer 150 ms", res, 0, string(d1.Bytes()))
	check("took >= 150 ms", b2i(el >= 150*time.Millisecond), 1, el.String())
	check("goroutine ran meanwhile (>= 5 ticks)", b2i(ticks >= 5), 1, fmt.Sprint(ticks, " ticks"))

	// Two requests on two channels, waited for in two goroutines.
	d2 := kdriver.DesBuf(make([]byte, 0, 32))
	ra, _ := ch.DoRequest(0, kdriver.Word(120), d1)
	rb, _ := ch2.DoRequest(0, kdriver.Word(30), d2)
	done := make(chan string, 2)
	go func() { ra.Wait(time.Time{}); done <- "120" }()
	go func() { rb.Wait(time.Time{}); done <- "30" }()
	first, second := <-done, <-done
	check("two goroutines: 30 ms first", b2i(first == "30" && second == "120"), 1, first+" then "+second)

	// A deadline: Wait returns, the request goes on, a second Wait gets it.
	rw, _ := ch.DoRequest(0, kdriver.Word(100), d1)
	_, err = rw.Wait(time.Now().Add(20 * time.Millisecond))
	check("wait with a 20 ms deadline: timed out", b2i(err == os.ErrDeadlineExceeded), 1, fmt.Sprint(err))
	res, _ = rw.Wait(time.Time{})
	check("then the request completes", res, 0, string(d1.Bytes()))

	rc, _ := ch.DoRequest(1, nil, nil)
	check("request wait: not done", b2i(rc.Done()), 0)
	ch.DoCancel(1 << 1)
	res, _ = rc.Wait(time.Time{})
	check("DoCancel", res, kdriver.KErrCancel)
	rf, _ := ch.DoRequest(2, nil, nil)
	res, _ = rf.Wait(time.Time{})
	check("request failed by the driver", res, kdriver.KErrArgument)
	rt, _ := ch.DoRequest(3, nil, nil)
	res, _ = rt.Wait(time.Time{})
	check("request needs TCB", res, kdriver.KErrPermission)

	n := 200
	t0 = time.Now()
	for i := 0; i < n; i++ {
		ch.DoControl(1, kdriver.Word(uint32(i)), nil)
	}
	per := time.Since(t0) / time.Duration(n)
	check("200 DoControl", 0, 0, per.String()+" each")
	n = 50
	t0 = time.Now()
	for i := 0; i < n; i++ {
		q, _ := ch.DoRequest(0, kdriver.Word(0), d1)
		q.Wait(time.Time{})
	}
	per = time.Since(t0) / time.Duration(n)
	check("50 DoRequest + Wait (0 ms timer)", 0, 0, per.String()+" each")

	// K5: kernel objects by name. The client's own name, a rename, and the take-over of a device name with a
	// channel that stays open on the old device (the USB/IP switch in small).
	cn := kdriver.DesBuf(make([]byte, 0, 128))
	_, err = ch.DoControl(11, nil, cn)
	check("client full name", b2i(err == nil && strings.Contains(string(cn.Bytes()), "golchang.exe")), 1, string(cn.Bytes()))
	_, err = ch.DoControl(10, kdriver.Des([]byte("GoLChan.None")), kdriver.Des([]byte("X")))
	check("rename an unknown device", code(err), kdriver.KErrNotFound)
	_, err = ch.DoControl(10, kdriver.Des([]byte("GoLChan.Two")), kdriver.Des([]byte("Bad:Name")))
	check("rename to an invalid name", code(err), -28) // KErrBadName
	_, err = ch.DoControl(10, kdriver.Des([]byte("GoLChan.Two")), kdriver.Des([]byte("GoLChan.Other")))
	check("rename GoLChan.Two -> GoLChan.Other", code(err), 0)
	_, err = kdriver.Create("GoLChan.Two", ver, 0, nil)
	check("open the old name", code(err), kdriver.KErrNotFound)
	co, err := kdriver.Create("GoLChan.Other", ver, 0, nil)
	check("open the new name", code(err), 0)
	if err == nil {
		r, _ = co.DoControl(5, nil, nil)
		check("new name is device 1", r, 1000)
		co.Close()
	}
	_, err = ch.DoControl(10, kdriver.Des([]byte("GoLChan.Other")), kdriver.Des([]byte("GoLChan.Two")))
	check("rename back", code(err), 0)

	held, err := kdriver.Create("GoLChan.Two", ver, 0, nil) // stays open across the switch
	check("open GoLChan.Two before the take-over", code(err), 0)
	_, err = ch.DoControl(12, nil, nil)
	check("take over the name GoLChan.Two", code(err), 0)
	tk, err := kdriver.Create("GoLChan.Two", ver, 0, nil)
	check("open GoLChan.Two after the take-over", code(err), 0)
	if err == nil {
		r, _ = tk.DoControl(5, nil, nil)
		check("now device 2 (the spare)", r, 2000)
		tk.Close()
	}
	r, _ = held.DoControl(5, nil, nil)
	check("the held channel is still device 1", r, 1000)
	hw, err := kdriver.Create("GoLChan.Two.Hw", ver, 0, nil)
	check("the old device under its new name", code(err), 0)
	if err == nil {
		hw.Close()
	}
	_, err = ch.DoControl(13, nil, nil)
	check("give the name back", code(err), 0)
	gb, err := kdriver.Create("GoLChan.Two", ver, 0, nil)
	if err == nil {
		r, _ = gb.DoControl(5, nil, nil)
		gb.Close()
	}
	check("GoLChan.Two is device 1 again", r, 1000)
	held.Close()
	rp, _ := ch2.DoRequest(1, nil, nil)
	ch2.Close()
	res, _ = rp.Wait(time.Time{})
	check("request pending at Close", res, kdriver.KErrCancel)
	ch.Close()
	fmt.Printf("golchan Go client: %d failures\n", fails)
	if fails != 0 {
		os.Exit(1)
	}
}
