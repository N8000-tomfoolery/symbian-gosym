package ipc

import (
	"bytes"
	"sync"
	"testing"
	"time"

	"gosym/symbian/internal/sys"
)

// These tests need the phone (gosym test --phone); elsewhere they are skipped. Server and client are this process.

const testServer = "gosymtest-ipc"

var (
	serveOnce sync.Once
	served    *Server
	serveErr  error
)

// server starts the test server once: 1 echo (arg0 in -> arg1 out upper case, completes with the length), 2 add
// (int0 + int1), 3 late (completes after int0 ms), 4 the client's SID, anything else KErrNotSupported.
func server(t *testing.T) {
	t.Helper()
	if !sys.Supported {
		t.Skip("needs the phone: gosym test --phone")
	}
	serveOnce.Do(func() {
		served, serveErr = Serve(testServer)
		if serveErr != nil {
			return
		}
		go func() {
			for ev := range served.Events() {
				if ev.Kind != Request {
					continue
				}
				m := ev.Msg
				switch m.Function {
				case 1:
					b, err := m.Read(0)
					if err != nil {
						m.Complete(KErrArgument)
						continue
					}
					m.Write(1, bytes.ToUpper(b))
					m.Complete(len(b))
				case 2:
					m.Complete(m.Int(0) + m.Int(1))
				case 3:
					go func(m *Message) {
						time.Sleep(time.Duration(m.Int(0)) * time.Millisecond)
						m.Complete(42)
					}(m)
				case 4:
					m.Complete(int(m.ClientSID()))
				default:
					m.Complete(-5)
				}
			}
		}()
	})
	if serveErr != nil {
		t.Fatalf("Serve: %v", serveErr)
	}
}

func connect(t *testing.T) *Session {
	t.Helper()
	server(t)
	c, err := Connect(testServer, Version{Major: 1}, 4)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(c.Close)
	return c
}

func TestServeTwiceFails(t *testing.T) {
	server(t)
	if _, err := Serve(testServer); err == nil {
		t.Error("a second server with the same name must fail (KErrAlreadyExists)")
	}
}

func TestCallInts(t *testing.T) {
	c := connect(t)
	r, err := c.Call(2, Int(2), Int(3))
	if err != nil || r.Code != 5 {
		t.Fatalf("add: %d, %v", r.Code, err)
	}
}

func TestCallDescriptors(t *testing.T) {
	c := connect(t)
	out := make([]byte, 64)
	r, err := c.Call(1, In([]byte("hello ipc")), Out(out))
	if err != nil || r.Code != 9 || string(out[:r.Len[1]]) != "HELLO IPC" {
		t.Fatalf("echo: code %d, %q, %v", r.Code, out[:r.Len[1]], err)
	}
}

func TestCallUnknownFunction(t *testing.T) {
	c := connect(t)
	if r, err := c.Call(99); err == nil || r.Code != -5 {
		t.Fatalf("unknown function: code %d, err %v; want -5 and an error", r.Code, err)
	}
}

func TestClientSID(t *testing.T) {
	c := connect(t)
	r, _ := c.Call(4)
	if uint32(r.Code) != sys.OwnSID() {
		t.Errorf("the server saw client SID %#x, want this program's %#x", uint32(r.Code), sys.OwnSID())
	}
}

// A call that completes later must not block the program: another goroutine keeps running meanwhile.
func TestLateCallLetsOthersRun(t *testing.T) {
	c := connect(t)
	ticks := 0
	done := make(chan struct{})
	go func() {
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
	start := time.Now()
	r, err := c.Call(3, Int(300))
	close(done)
	if err != nil || r.Code != 42 {
		t.Fatalf("late: %d, %v", r.Code, err)
	}
	if d := time.Since(start); d < 280*time.Millisecond || d > 3*time.Second {
		t.Errorf("late call took %v, want about 300 ms", d)
	}
	if ticks < 10 {
		t.Errorf("the other goroutine ran %d times during the call, want about 30", ticks)
	}
}

func TestStartAndWaitWithDeadline(t *testing.T) {
	c := connect(t)
	p, err := c.Start(3, Int(400))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Wait(time.Now().Add(100 * time.Millisecond)); err == nil {
		t.Fatal("a 400 ms call must not be done after 100 ms")
	}
	r, err := p.Wait(time.Time{}) // the call still runs: wait again with the same Pending
	if err != nil || r.Code != 42 {
		t.Fatalf("second Wait: %d, %v", r.Code, err)
	}
}

func TestConnectMissingServer(t *testing.T) {
	server(t)
	if _, err := Connect("gosymtest-no-such-server", Version{Major: 1}, -1); err == nil {
		t.Error("connecting to a missing server must fail (KErrNotFound)")
	}
}

func TestServeSharing(t *testing.T) {
	server(t)
	const name = "gosymtest-ipc-shared"
	s, err := ServeSharing(name, SharableSessions)
	if err != nil {
		t.Fatalf("ServeSharing: %v", err)
	}
	go func() {
		for ev := range s.Events() {
			if ev.Kind == Request {
				ev.Msg.Complete(7)
			}
		}
	}()
	c, err := Connect(name, Version{Major: 1}, 2)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer c.Close()
	if r, err := c.Call(1); err != nil || r.Code != 7 {
		t.Fatalf("call: %d, %v", r.Code, err)
	}
	if _, err := ServeSharing("gosymtest-ipc-bad", Sharing(3)); err == nil {
		t.Error("a sharing value outside TServerType must fail (KErrArgument)")
	}
}
