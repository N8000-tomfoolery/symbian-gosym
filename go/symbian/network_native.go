//go:build gosym_native

package symbian

/*
int gs_net_start_on(int n, int iap);
int gs_net_iap_on(int n);
void gs_net_reset_on(int n);
int gs_net_stop_on(int n);
int gs_dns_start_on(int n, const char *name, int len);
unsigned int gs_dns_addr_on(int n);
int gs_sock_open_on(int n, int stream);
unsigned int gs_net_local_ip_on(int n);
int gs_sock_connect(int h, unsigned int ip, int port);
int gs_sock_bind(int h, int port);
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"
	"unsafe"
)

// A Network is a connection over one access point (IAP) with its own sockets and DNS. Default is the program's
// default connection, the one net.Dial and net.ListenUDP use (gosym.toml "iap", else the access point query).
// NetworkFor gives a network for a given access point, for a program that serves others and must use their access
// point (gohttpd: each app's requests go over the app's own access point, not over whichever network came up
// first). runtime/net.cpp has room for the default and 3 more.
type Network struct {
	n   int // slot in runtime/net.cpp; 0 is the default connection
	iap int // the access point asked for (0 for the default: its own choice)
	mu  sync.Mutex
	dns sync.Mutex // one lookup at a time per network
}

const maxNetworks = 4

var (
	netsMu sync.Mutex
	nets   [maxNetworks]*Network
)

// ErrNoNetworkSlot: more access points at the same time than runtime/net.cpp has networks for.
var ErrNoNetworkSlot = errors.New("symbian: no free network (the default and 3 more access points at a time)")

// Default is the program's default network.
func Default() *Network {
	netsMu.Lock()
	defer netsMu.Unlock()
	if nets[0] == nil {
		nets[0] = &Network{n: 0}
	}
	return nets[0]
}

// NetworkFor returns the network of access point iap: Default for iap <= 0; the network already made for iap; the
// default network when it is up on iap; else a network of its own (made on first use, kept for the program's
// lifetime). So one access point keeps one network, whichever came up first.
func NetworkFor(iap int) (*Network, error) {
	if iap <= 0 {
		return Default(), nil
	}
	d := Default()
	netsMu.Lock()
	defer netsMu.Unlock()
	for _, nw := range nets[1:] {
		if nw != nil && nw.iap == iap {
			return nw, nil
		}
	}
	if d.IAP() == iap {
		return d, nil
	}
	for i := 1; i < maxNetworks; i++ {
		if nets[i] == nil {
			nets[i] = &Network{n: i, iap: iap}
			return nets[i], nil
		}
	}
	return nil, ErrNoNetworkSlot
}

func (nw *Network) String() string {
	if nw.n == 0 {
		return fmt.Sprintf("default network (IAP %d)", nw.IAP())
	}
	return fmt.Sprintf("network of IAP %d", nw.iap)
}

// IAP is the access point the network is up on (0 while it is not up).
func (nw *Network) IAP() int { return int(C.gs_net_iap_on(C.int(nw.n))) }

// Up starts the connection if it is not up and returns its access point. A network of NetworkFor starts without the
// access point query; the default network as NetUp.
func (nw *Network) Up() (int, error) {
	if nw.n == 0 {
		return NetUp()
	}
	nw.mu.Lock()
	defer nw.mu.Unlock()
	r := int(C.gs_net_start_on(C.int(nw.n), C.int(nw.iap)))
	if r == opPending {
		r, _ = wait(-1-2*nw.n, time.Time{})
	}
	if r < 0 {
		return 0, symErr(fmt.Sprintf("connect to the network of IAP %d", nw.iap), r)
	}
	return r, nil
}

// reconnect: the network went down (KErrNotReady): a new connection on the same access point.
func (nw *Network) reconnect() error {
	if nw.n == 0 {
		return reconnect()
	}
	nw.mu.Lock()
	C.gs_net_reset_on(C.int(nw.n))
	nw.mu.Unlock()
	_, err := nw.Up()
	return err
}

func (nw *Network) socket(stream bool) (int, error) {
	if _, err := nw.Up(); err != nil {
		return -1, err
	}
	h := int(C.gs_sock_open_on(C.int(nw.n), C.int(boolInt(stream))))
	if h == errNotReady { // the network went down: a new connection, then once more
		if err := nw.reconnect(); err != nil {
			return -1, err
		}
		h = int(C.gs_sock_open_on(C.int(nw.n), C.int(boolInt(stream))))
	}
	if h < 0 {
		return -1, symErr("socket", h)
	}
	return h, nil
}

// LookupHost resolves name to an IPv4 address with this network's DNS.
func (nw *Network) LookupHost(name string) (netip.Addr, error) {
	if a, err := netip.ParseAddr(name); err == nil {
		return a, nil
	}
	if nw.n == 0 {
		return netdev{}.GetHostByName(name)
	}
	if _, err := nw.Up(); err != nil {
		return netip.Addr{}, err
	}
	if len(name) == 0 {
		return netip.Addr{}, errors.New("symbian: empty host name")
	}
	nw.dns.Lock()
	defer nw.dns.Unlock()
	lookup := func() error {
		r := int(C.gs_dns_start_on(C.int(nw.n), (*C.char)(unsafe.Pointer(unsafe.StringData(name))), C.int(len(name))))
		_, err := run("lookup "+name, -2-2*nw.n, r, time.Time{})
		return err
	}
	err := lookup()
	if e, ok := err.(*Error); ok && e.Code == errNotReady {
		if err = nw.reconnect(); err == nil {
			err = lookup()
		}
	}
	if err != nil {
		return netip.Addr{}, err
	}
	return addr4(uint32(C.gs_dns_addr_on(C.int(nw.n)))), nil
}

// LocalIP is the phone's address on this network.
func (nw *Network) LocalIP() (netip.Addr, error) {
	if _, err := nw.Up(); err != nil {
		return netip.Addr{}, err
	}
	ip := uint32(C.gs_net_local_ip_on(C.int(nw.n)))
	if ip == 0 {
		return netip.Addr{}, errors.New("symbian: no local address")
	}
	return addr4(ip), nil
}

// Dial makes a TCP connection over this network (network "tcp" or "tcp4"). Matches http.Transport.DialContext.
func (nw *Network) Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	if network != "tcp" && network != "tcp4" {
		return nil, errors.New("symbian: Network.Dial supports tcp only")
	}
	return nw.dialTCP(ctx, addr)
}

// dialTCP connects; the result is a TLSConn without TLS (Read and Write go straight to the socket).
func (nw *Network) dialTCP(ctx context.Context, addr string) (*TLSConn, error) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return nil, err
	}
	ip, err := nw.LookupHost(host)
	if err != nil {
		return nil, err
	}
	fd, err := nw.socket(true)
	if err != nil {
		return nil, err
	}
	deadline, _ := ctx.Deadline()
	ap := netip.AddrPortFrom(ip, uint16(port))
	ip32, _ := ip4(ip)
	r := int(C.gs_sock_connect(C.int(fd), C.uint(ip32), C.int(port)))
	if _, err := runCtx(ctx, "connect "+ap.String(), fd, r, deadline); err != nil {
		netdev{}.Close(fd)
		return nil, err
	}
	return &TLSConn{fd: fd, remote: ap, host: host}, nil
}

// DialTLS is the package's DialTLS over this network.
func (nw *Network) DialTLS(ctx context.Context, addr, serverName string, alpn []string) (*TLSConn, error) {
	c, err := nw.dialTCP(ctx, addr)
	if err != nil {
		return nil, err
	}
	if serverName == "" {
		serverName = c.host
	}
	deadline, _ := ctx.Deadline()
	if err := startTLS(ctx, c, serverName, alpn, deadline); err != nil {
		netdev{}.Close(c.fd)
		return nil, err
	}
	return c, nil
}

// ListenPacket opens a UDP socket on this network (a local port of the stack's choice), for example for QUIC.
func (nw *Network) ListenPacket() (net.PacketConn, error) {
	fd, err := nw.socket(false)
	if err != nil {
		return nil, err
	}
	if err := (netdev{}).Bind(fd, netip.AddrPort{}); err != nil {
		netdev{}.Close(fd)
		return nil, err
	}
	return &udpConn{fd: fd}, nil
}

// udpConn is a UDP socket of a Network (net.PacketConn).
type udpConn struct {
	fd       int
	mu       sync.Mutex
	rdl, wdl time.Time
	closed   bool
}

func (u *udpConn) state(read bool) (time.Time, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if read {
		return u.rdl, u.closed
	}
	return u.wdl, u.closed
}

func (u *udpConn) ReadFrom(b []byte) (int, net.Addr, error) {
	dl, closed := u.state(true)
	if closed {
		return 0, nil, net.ErrClosed
	}
	n, from, err := netdev{}.RecvFrom(u.fd, b, dl)
	if err != nil {
		return 0, nil, err
	}
	return n, net.UDPAddrFromAddrPort(from), nil
}

func (u *udpConn) WriteTo(b []byte, addr net.Addr) (int, error) {
	dl, closed := u.state(false)
	if closed {
		return 0, net.ErrClosed
	}
	ua, ok := addr.(*net.UDPAddr)
	if !ok {
		return 0, errors.New("symbian: WriteTo needs a *net.UDPAddr")
	}
	return netdev{}.SendTo(u.fd, b, ua.AddrPort(), dl)
}

func (u *udpConn) Close() error {
	u.mu.Lock()
	if u.closed {
		u.mu.Unlock()
		return nil
	}
	u.closed = true
	u.mu.Unlock()
	return netdev{}.Close(u.fd)
}

func (u *udpConn) LocalAddr() net.Addr { return &net.UDPAddr{} }

func (u *udpConn) SetDeadline(t time.Time) error {
	u.mu.Lock()
	u.rdl, u.wdl = t, t
	u.mu.Unlock()
	return nil
}

func (u *udpConn) SetReadDeadline(t time.Time) error {
	u.mu.Lock()
	u.rdl = t
	u.mu.Unlock()
	return nil
}

func (u *udpConn) SetWriteDeadline(t time.Time) error {
	u.mu.Lock()
	u.wdl = t
	u.mu.Unlock()
	return nil
}

// netStopOn stops network n's interface (tests).
func (nw *Network) stop() int { return int(C.gs_net_stop_on(C.int(nw.n))) }

func resetNet(n int) { C.gs_net_reset_on(C.int(n)) }
