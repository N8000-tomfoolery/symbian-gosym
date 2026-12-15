//go:build !gosym_native && !wasip1

package symbian

import (
	"context"
	"errors"
	"net"
	"net/netip"
)

// Network: on the PC, every network is the PC's own network (net.Dialer); DialTLS needs the phone. See
// network_native.go.
type Network struct{ n, iap int }

// ErrNoNetworkSlot: see network_native.go.
var ErrNoNetworkSlot = errors.New("symbian: no free network")

var defaultNetwork = &Network{}

func Default() *Network { return defaultNetwork }

var otherNetworks = map[int]*Network{}

func NetworkFor(iap int) (*Network, error) {
	if iap <= 0 {
		return defaultNetwork, nil
	}
	if otherNetworks[iap] == nil {
		otherNetworks[iap] = &Network{iap: iap}
	}
	return otherNetworks[iap], nil
}

func (nw *Network) String() string { return "the PC's network" }
func (nw *Network) IAP() int       { return nw.iap }
func (nw *Network) Up() (int, error) {
	return nw.iap, nil
}

func (nw *Network) LookupHost(name string) (netip.Addr, error) {
	if a, err := netip.ParseAddr(name); err == nil {
		return a, nil
	}
	as, err := net.DefaultResolver.LookupNetIP(context.Background(), "ip4", name)
	if err != nil {
		return netip.Addr{}, err
	}
	return as[0], nil
}

func (nw *Network) LocalIP() (netip.Addr, error) {
	return netip.Addr{}, errors.New("symbian: LocalIP on the PC")
}

func (nw *Network) Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, network, addr)
}

func (nw *Network) DialTLS(ctx context.Context, addr, serverName string, alpn []string) (*TLSConn, error) {
	return DialTLS(ctx, addr, serverName, alpn)
}

func (nw *Network) ListenPacket() (net.PacketConn, error) {
	return net.ListenUDP("udp4", &net.UDPAddr{})
}

func resetNet(n int) {}

const maxNetworks = 4
