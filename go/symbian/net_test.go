package symbian

import (
	"net"
	"testing"
	"time"
)

// The PC as qembian's phone sees it, with examples/gonet/test-servers.sh running (TCP echo on 8086).
const echoAddr = "10.0.3.2:8086"

func needNet(t *testing.T) {
	t.Helper()
	if !OnPhone {
		t.Skip("needs the phone with a network (gosym test --phone; answer the access point query)")
	}
	if _, err := NetUp(); err != nil {
		t.Fatalf("NetUp: %v", err)
	}
}

func echo(t *testing.T, msg string) error {
	t.Helper()
	c, err := net.Dial("tcp", echoAddr)
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.Write([]byte(msg)); err != nil {
		return err
	}
	buf := make([]byte, len(msg))
	n, err := c.Read(buf)
	if err != nil {
		return err
	}
	if string(buf[:n]) != msg {
		t.Errorf("echo %q, want %q", buf[:n], msg)
	}
	return nil
}

func TestEcho(t *testing.T) {
	needNet(t)
	if err := echo(t, "ping 5800"); err != nil {
		t.Fatal(err)
	}
}

// gohttp issue #2: after the connection went down (a network change), the next dial must work again: gosym starts
// a new connection on the same access point instead of failing with -18 (KErrNotReady) until the program restarts.
func TestReconnectAfterConnectionStopped(t *testing.T) {
	needNet(t)
	iap := IAP()
	if r := netStop(); r == -46 {
		t.Skip("stopping the connection needs NetworkControl: gosym test --phone --caps NetworkControl")
	} else if r != 0 {
		t.Fatalf("stopping the connection: %d", r)
	}
	time.Sleep(time.Second)
	if err := echo(t, "after stop"); err != nil {
		t.Fatalf("dial after the connection stopped: %v (issue #2: no recovery)", err)
	}
	if IAP() != iap {
		t.Errorf("reconnected on IAP %d, want the same IAP %d", IAP(), iap)
	}
}
