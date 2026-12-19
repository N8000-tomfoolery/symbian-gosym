//go:build !gosym_kernel

package kernel

import (
	"testing"
	"time"
)

type testChan struct{ req *ClientRequest }

func (t *testChan) HandleMsg(m *Message) {
	switch {
	case m.Id == ECloseMsg:
	case m.Id == ECancelMsg:
		if t.req != nil && m.Arg[0]&(1<<uint(t.req.ReqNo)) != 0 {
			t.req.Complete(KErrCancel)
			t.req = nil
		}
		m.Complete(KErrNone)
	case m.IsControl() && m.Function() == 1:
		m.Complete(int(m.Arg[0]) + 1)
	case m.IsRequest() && m.Function() == 0: // completes at once
		r := m.TakeRequest()
		m.Complete(KErrNone)
		r.Complete(7)
	case m.IsRequest() && m.Function() == 1: // waits for a cancel or the close
		t.req = m.TakeRequest()
		m.Complete(KErrNone)
	case m.IsRequest() && m.Function() == 2:
		m.Complete(KErrArgument) // not taken: the client's status gets it (in the kernel glue)
	}
	// control 0: not completed: KErrNotSupported
}

func recv(t *testing.T, ch <-chan int, what string) int {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(2 * time.Second):
		t.Fatalf("%s: no result", what)
		return 0
	}
}

func TestServeChannelsHost(t *testing.T) {
	var gotUnit int
	var gotInfo string
	var gotVer Version
	go ServeChannels(func(c *Channel, client *Thread) (LogicalChannel, error) {
		if c.Unit == 5 {
			return nil, Error(KErrNotSupported)
		}
		gotUnit, gotInfo, gotVer = c.Unit, string(c.Info), c.Version
		if err := client.RawRead(0x1000, make([]byte, 4)); err != Error(KErrNotSupported) {
			t.Errorf("client memory on the PC: %v", err)
		}
		return &testChan{}, nil
	})
	ver := uint32(2<<24 | 1<<16 | 3)
	if r := recv(t, InjectMessage(1, 0, ECreateMsg, [3]uint32{1, ver, 0}, []byte("info")), "create"); r != KErrNone {
		t.Fatalf("create: %d", r)
	}
	if gotUnit != 1 || gotInfo != "info" || gotVer != (Version{2, 1, 3}) {
		t.Fatalf("create values: %d %q %+v", gotUnit, gotInfo, gotVer)
	}
	if r := recv(t, InjectMessage(2, 0, ECreateMsg, [3]uint32{5, ver, 0}, nil), "refused"); r != KErrNotSupported {
		t.Fatalf("refused create: %d", r)
	}
	if r := recv(t, InjectMessage(1, 0, 1, [3]uint32{41}, nil), "control 1"); r != 42 {
		t.Fatalf("control 1: %d", r)
	}
	if r := recv(t, InjectMessage(1, 0, 0, [3]uint32{}, nil), "control 0"); r != KErrNotSupported {
		t.Fatalf("control 0: %d", r)
	}
	ch := InjectMessage(1, 0, ^0, [3]uint32{0x100, 0, 0}, nil)
	if r, c := recv(t, ch, "request 0"), recv(t, ch, "request 0 completion"); r != KErrNone || c != 7 {
		t.Fatalf("request 0: %d %d", r, c)
	}
	ch = InjectMessage(1, 0, ^1, [3]uint32{0x104, 0, 0}, nil)
	if r := recv(t, ch, "request 1"); r != KErrNone {
		t.Fatalf("request 1: %d", r)
	}
	if r := recv(t, InjectMessage(1, 0, ECancelMsg, [3]uint32{1 << 1}, nil), "cancel"); r != KErrNone {
		t.Fatalf("cancel: %d", r)
	}
	if c := recv(t, ch, "request 1 completion"); c != KErrCancel {
		t.Fatalf("request 1 after cancel: %d", c)
	}
	if r := recv(t, InjectMessage(1, 0, ^2, [3]uint32{0x108, 0, 0}, nil), "request 2"); r != KErrArgument {
		t.Fatalf("request 2: %d", r)
	}
	// A request still taken at close gets KErrCancel.
	ch = InjectMessage(1, 0, ^1, [3]uint32{0x10c, 0, 0}, nil)
	recv(t, ch, "request 1 again")
	if r := recv(t, InjectMessage(1, 0, ECloseMsg, [3]uint32{}, nil), "close"); r != KErrNone {
		t.Fatalf("close: %d", r)
	}
	if c := recv(t, ch, "request 1 at close"); c != KErrCancel {
		t.Fatalf("request 1 at close: %d", c)
	}
	if r := recv(t, InjectMessage(1, 0, 1, [3]uint32{1}, nil), "after close"); r != KErrNotReady {
		t.Fatalf("message after close: %d", r)
	}
}
