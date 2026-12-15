//go:build wasip1

package symbian

import (
	"context"
	"errors"
	"net"
	"net/netip"
)

// Network: the wasm backends have no networking (see network_native.go).
type Network struct{ n, iap int }

var (
	errNoNet = errors.New("symbian: networking needs compiler = \"tinygo-native\"")
	// ErrNoNetworkSlot: see network_native.go.
	ErrNoNetworkSlot = errors.New("symbian: no free network")
	defaultNetwork   = &Network{}
)

const maxNetworks = 4

func Default() *Network                                        { return defaultNetwork }
func NetworkFor(iap int) (*Network, error)                     { return nil, errNoNet }
func (nw *Network) String() string                             { return "no network (wasm)" }
func (nw *Network) IAP() int                                   { return 0 }
func (nw *Network) Up() (int, error)                           { return 0, errNoNet }
func (nw *Network) LookupHost(name string) (netip.Addr, error) { return netip.Addr{}, errNoNet }
func (nw *Network) LocalIP() (netip.Addr, error)               { return netip.Addr{}, errNoNet }
func (nw *Network) Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	return nil, errNoNet
}
func (nw *Network) DialTLS(ctx context.Context, addr, serverName string, alpn []string) (*TLSConn, error) {
	return nil, errNoNet
}
func (nw *Network) ListenPacket() (net.PacketConn, error) { return nil, errNoNet }
func resetNet(n int)                                      {}
