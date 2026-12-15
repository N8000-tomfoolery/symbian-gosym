package symbian

import (
	"context"
	"errors"
	"testing"
	"time"
)

// Networks per access point (gohttp issue #3). qembian's 5800 has one working access point (IAP 1, WLAN), so these
// tests check what a second one needs: its own connection and DNS on a network of its own, no fallback to another
// network for an access point that does not come up, the default reused for its own access point, and a clear error
// when the networks run out.

func TestNetworkForDefaultIAP(t *testing.T) {
	needNet(t)
	d := Default()
	nw, err := NetworkFor(d.IAP())
	if err != nil || nw != d {
		t.Fatalf("NetworkFor(%d) = %v, %v; want the default network", d.IAP(), nw, err)
	}
	if nw, _ := NetworkFor(0); nw != d {
		t.Errorf("NetworkFor(0) must be the default network")
	}
}

// A network of its own (slot 1) on the same access point: its own connection, DNS and sockets, next to the default.
func TestOwnNetworkConnectionDNSAndDial(t *testing.T) {
	needNet(t)
	nw := &Network{n: 1, iap: Default().IAP()}
	defer resetNet(1)
	if iap, err := nw.Up(); err != nil || iap != nw.iap {
		t.Fatalf("Up: %d, %v; want IAP %d", iap, err, nw.iap)
	}
	if a, err := nw.LookupHost("example.com"); err != nil || !a.Is4() {
		t.Errorf("LookupHost on the own network: %v, %v", a, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := nw.Dial(ctx, "tcp", echoAddr)
	if err != nil {
		t.Fatalf("Dial on the own network: %v", err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	c.Write([]byte("own network"))
	buf := make([]byte, 32)
	if n, err := c.Read(buf); err != nil || string(buf[:n]) != "own network" {
		t.Errorf("echo on the own network: %q, %v", buf[:n], err)
	}
	pc, err := nw.ListenPacket()
	if err != nil {
		t.Fatalf("ListenPacket on the own network: %v", err)
	}
	pc.Close()
}

// An access point that does not come up must fail, not use another network (the isolation gohttpd relies on).
func TestMissingIAPDoesNotFallBack(t *testing.T) {
	needNet(t)
	nw, err := NetworkFor(97)
	if err != nil {
		t.Fatal(err)
	}
	if nw == Default() {
		t.Fatal("NetworkFor(97) returned the default network")
	}
	if _, err := nw.Up(); err == nil {
		t.Fatal("IAP 97 does not exist in this phone: Up must fail")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if c, err := nw.Dial(ctx, "tcp", echoAddr); err == nil {
		c.Close()
		t.Fatal("Dial on IAP 97 worked: it went over another network")
	}
	if n2, _ := NetworkFor(97); n2 != nw {
		t.Error("NetworkFor(97) twice must give the same network")
	}
}

// The last test: it takes the remaining slots for the rest of the program.
func TestNetworksRunOut(t *testing.T) {
	needNet(t)
	var err error
	for iap := 101; iap < 101+maxNetworks; iap++ {
		if _, err = NetworkFor(iap); err != nil {
			break
		}
	}
	if !errors.Is(err, ErrNoNetworkSlot) {
		t.Fatalf("after %d access points: %v, want ErrNoNetworkSlot", maxNetworks, err)
	}
}
