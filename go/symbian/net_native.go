//go:build gosym_native

package symbian

// Networking for the native backend. TinyGo's net package sends every socket operation to a "netdev"; this file
// is the Symbian one, on runtime/net.cpp (RSocketServ, one RConnection, RSocket, RHostResolver). Importing
// gosym/symbian registers it, so net.Dial, net.Listen and net/http work. The program needs the NetworkServices
// capability (capabilities = ["NetworkServices"] in gosym.toml).
//
// The connection starts at the first network use: with the IAP of SetIAP or gosym.toml "iap", or else the phone's
// access point query. Operations are asynchronous on the Symbian side; Go polls them and lets other goroutines run
// in between, so a slow socket does not stop the program.

/*
int gs_net_poll(int h, int ms);
void gs_net_cancel(int h);
int gs_net_start(int iap);
int gs_net_iap(void);
int gs_net_stop(void);
void gs_net_reset(void);
int gs_net_default_iap(void);
int gs_dns_start(const char *name, int len);
unsigned int gs_dns_addr(void);
int gs_sock_open(int stream);
int gs_sock_connect(int h, unsigned int ip, int port);
int gs_sock_bind(int h, int port);
int gs_sock_listen(int h, int backlog);
int gs_sock_accept(int h);
int gs_sock_remote(int h, unsigned int *ip, int *port);
int gs_sock_send(int h, const void *buf, int len);
int gs_sock_recv(int h, int max);
int gs_sock_take(int h, void *dst, int max);
int gs_sock_sendto(int h, const void *buf, int len, unsigned int ip, int port);
int gs_sock_recvfrom(int h, int max);
int gs_sock_from(int h, unsigned int *ip, int *port);
int gs_sock_close(int h);
unsigned int gs_net_local_ip(void);
*/
import "C"

import (
	"errors"
	"io"
	"net/netip"
	"os"
	"sync"
	"time"
	"unsafe"

	"gosym/symbian/internal/sys"

	_ "net" // the netdev is registered in package net (useNetdev below)
)

const (
	opPending = -1000000
	hConn     = -1
	hDNS      = -2
	sendChunk = 8192
)

func symErr(op string, code int) error {
	if code == -25 {
		return io.EOF
	}
	return &Error{Op: op, Code: code}
}

var iapChoice = -1 // -1: gosym.toml "iap" (0 there: ask)

// SetIAP sets the access point for the connection, before the first network use. 0 shows the phone's access point
// query. Without a call, gosym.toml "iap" applies (default 0).
func SetIAP(id int) { iapChoice = id }

// IAP returns the access point of the running connection, 0 when the connection is not up.
func IAP() int { return int(C.gs_net_iap()) }

// netStop stops the connection (tests: a network change).
func netStop() int { return int(C.gs_net_stop()) }

// LocalIP returns the phone's IPv4 address on the connection (starting it if needed), for example to show where a
// server on the phone can be reached.
func LocalIP() (netip.Addr, error) { return netdev{}.Addr() }

// NetUp starts the connection now (with the access point query if no IAP is set) and returns its IAP. Network
// calls do this on their own; call it to choose when the query appears.
// One connection start and one DNS lookup at a time: net.cpp has one RConnection and one RHostResolver, and a
// second request on a busy resolver panics the program (ESock_client 15, ETwice). Go's net/http resolves hosts
// from several goroutines at once.
var netUpMu, dnsMu sync.Mutex

func NetUp() (int, error) {
	netUpMu.Lock()
	defer netUpMu.Unlock()
	iap := iapChoice
	if iap < 0 {
		iap = int(C.gs_net_default_iap())
	}
	if lastIAP > 0 {
		iap = lastIAP // a new connection after a network change: the same access point, no query
	}
	r := int(C.gs_net_start(C.int(iap)))
	if r == opPending {
		r, _ = wait(hConn, time.Time{})
	}
	if r < 0 {
		return 0, symErr("connect to network", r)
	}
	lastIAP = r
	return r, nil
}

// lastIAP is the access point of the last connection that came up: a new connection after a reset uses it.
var lastIAP int

// errNotReady is KErrNotReady: what sockets and DNS give when the connection under them went down.
const errNotReady = -18

// reconnect forgets a connection that went down (gs_net_reset) and starts a new one on the same access point.
// gohttp issue #2: without it, every socket failed with -18 until the program restarted.
func reconnect() error {
	netUpMu.Lock()
	C.gs_net_reset()
	netUpMu.Unlock()
	_, err := NetUp()
	return err
}

// txHandle selects a socket's send operation (net.cpp GS_TX): sends and receives run independently.
const txHandle = 0x10000

// wait polls handle h until its operation ends or the deadline passes.
func wait(h int, deadline time.Time) (int, error) {
	for {
		r := int(C.gs_net_poll(C.int(h), 0))
		if r != opPending {
			return r, nil
		}
		if !deadline.IsZero() && time.Now().After(deadline) {
			C.gs_net_cancel(C.int(h))
			return 0, os.ErrDeadlineExceeded
		}
		sys.WaitEvent(deadline, nil) // until a request of this program completes (TinyGo patch 7)
	}
}

// run finishes an operation that may have returned opPending.
func run(op string, h int, r int, deadline time.Time) (int, error) {
	if r == opPending {
		var err error
		if r, err = wait(h, deadline); err != nil {
			return 0, err
		}
	}
	if r < 0 {
		return 0, symErr(op, r)
	}
	return r, nil
}

func addr4(ip uint32) netip.Addr {
	return netip.AddrFrom4([4]byte{byte(ip >> 24), byte(ip >> 16), byte(ip >> 8), byte(ip)})
}

func ip4(a netip.Addr) (uint32, error) {
	if !a.Is4() && !a.Is4In6() {
		return 0, errors.New("symbian: only IPv4 is supported")
	}
	b := a.Unmap().As4()
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3]), nil
}

// netdever is net's (unexported) netdev interface; the method sets must match.
type netdever interface {
	GetHostByName(name string) (netip.Addr, error)
	Addr() (netip.Addr, error)
	Socket(domain int, stype int, protocol int) (sockfd int, _ error)
	Bind(sockfd int, ip netip.AddrPort) error
	Connect(sockfd int, host string, ip netip.AddrPort) error
	Listen(sockfd int, backlog int) error
	Accept(sockfd int) (int, netip.AddrPort, error)
	Send(sockfd int, buf []byte, flags int, deadline time.Time) (int, error)
	Recv(sockfd int, buf []byte, flags int, deadline time.Time) (int, error)
	Close(sockfd int) error
	SetSockOpt(sockfd int, level int, opt int, value interface{}) error
}

//go:linkname useNetdev net.useNetdev
func useNetdev(dev netdever)

func init() { useNetdev(&netdev{}) }

type netdev struct{}

func (netdev) GetHostByName(name string) (netip.Addr, error) {
	if a, err := netip.ParseAddr(name); err == nil {
		return a, nil
	}
	if _, err := NetUp(); err != nil {
		return netip.Addr{}, err
	}
	if len(name) == 0 {
		return netip.Addr{}, errors.New("symbian: empty host name")
	}
	dnsMu.Lock()
	defer dnsMu.Unlock()
	lookup := func() error {
		r := int(C.gs_dns_start((*C.char)(unsafe.Pointer(unsafe.StringData(name))), C.int(len(name))))
		_, err := run("lookup "+name, hDNS, r, time.Time{})
		return err
	}
	err := lookup()
	if e, ok := err.(*Error); ok && e.Code == errNotReady { // the connection went down: a new one, then once more
		if err = reconnect(); err == nil {
			err = lookup()
		}
	}
	if err != nil {
		return netip.Addr{}, err
	}
	return addr4(uint32(C.gs_dns_addr())), nil
}

func (netdev) Addr() (netip.Addr, error) {
	if _, err := NetUp(); err != nil {
		return netip.Addr{}, err
	}
	ip := uint32(C.gs_net_local_ip())
	if ip == 0 {
		return netip.Addr{}, errors.New("symbian: no local address")
	}
	return addr4(ip), nil
}

func (netdev) Socket(domain int, stype int, protocol int) (int, error) {
	if protocol == 0xFE {
		return -1, errors.New("symbian: TLS sockets are not supported (TinyGo's crypto/tls needs TLS in the netdev)")
	}
	if stype != 1 && stype != 2 {
		return -1, errors.New("symbian: only TCP and UDP sockets")
	}
	if _, err := NetUp(); err != nil {
		return -1, err
	}
	h := int(C.gs_sock_open(boolInt(stype == 1)))
	if h == errNotReady { // the connection went down: a new one, then once more
		if err := reconnect(); err != nil {
			return -1, err
		}
		h = int(C.gs_sock_open(boolInt(stype == 1)))
	}
	if h < 0 {
		return -1, symErr("socket", h)
	}
	return h, nil
}

func boolInt(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

func (netdev) Bind(fd int, ap netip.AddrPort) error {
	if r := int(C.gs_sock_bind(C.int(fd), C.int(ap.Port()))); r < 0 {
		return symErr("bind", r)
	}
	return nil
}

func (netdev) Connect(fd int, host string, ap netip.AddrPort) error {
	ip, err := ip4(ap.Addr())
	if err != nil {
		return err
	}
	r := int(C.gs_sock_connect(C.int(fd), C.uint(ip), C.int(ap.Port())))
	_, err = run("connect "+ap.String(), fd, r, time.Time{})
	return err
}

func (netdev) Listen(fd int, backlog int) error {
	if r := int(C.gs_sock_listen(C.int(fd), C.int(backlog))); r < 0 {
		return symErr("listen", r)
	}
	return nil
}

func (netdev) Accept(fd int) (int, netip.AddrPort, error) {
	n, err := run("accept", fd, int(C.gs_sock_accept(C.int(fd))), time.Time{})
	if err != nil {
		return -1, netip.AddrPort{}, err
	}
	var ip C.uint
	var port C.int
	C.gs_sock_remote(C.int(n), &ip, &port)
	return n, netip.AddrPortFrom(addr4(uint32(ip)), uint16(port)), nil
}

func (netdev) Send(fd int, buf []byte, flags int, deadline time.Time) (int, error) {
	total := 0
	for total < len(buf) {
		n := len(buf) - total
		if n > sendChunk {
			n = sendChunk
		}
		r := int(C.gs_sock_send(C.int(fd), unsafe.Pointer(&buf[total]), C.int(n)))
		sent, err := run("send", fd|txHandle, r, deadline)
		if err != nil {
			return total, err
		}
		total += sent
	}
	return total, nil
}

func (netdev) Recv(fd int, buf []byte, flags int, deadline time.Time) (int, error) {
	if len(buf) == 0 {
		return 0, nil
	}
	n, err := run("receive", fd, int(C.gs_sock_recv(C.int(fd), C.int(len(buf)))), deadline)
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, io.EOF
	}
	return int(C.gs_sock_take(C.int(fd), unsafe.Pointer(&buf[0]), C.int(len(buf)))), nil
}

// SendTo and RecvFrom: unconnected UDP (gosym's packetNetdev in TinyGo's net, runtime/udpsock_gosym.go).
func (netdev) SendTo(fd int, buf []byte, to netip.AddrPort, deadline time.Time) (int, error) {
	ip, err := ip4(to.Addr())
	if err != nil {
		return 0, err
	}
	if len(buf) == 0 {
		return 0, nil
	}
	if len(buf) > sendChunk {
		return 0, errors.New("symbian: datagram larger than the send buffer")
	}
	r := int(C.gs_sock_sendto(C.int(fd), unsafe.Pointer(&buf[0]), C.int(len(buf)), C.uint(ip), C.int(to.Port())))
	return run("send to "+to.String(), fd|txHandle, r, deadline)
}

func (netdev) RecvFrom(fd int, buf []byte, deadline time.Time) (int, netip.AddrPort, error) {
	if len(buf) == 0 {
		return 0, netip.AddrPort{}, nil
	}
	if _, err := run("receive from", fd, int(C.gs_sock_recvfrom(C.int(fd), C.int(len(buf)))), deadline); err != nil {
		return 0, netip.AddrPort{}, err
	}
	var ip C.uint
	var port C.int
	C.gs_sock_from(C.int(fd), &ip, &port)
	n := int(C.gs_sock_take(C.int(fd), unsafe.Pointer(&buf[0]), C.int(len(buf))))
	return n, netip.AddrPortFrom(addr4(uint32(ip)), uint16(port)), nil
}

func (netdev) Close(fd int) error {
	r := int(C.gs_sock_close(C.int(fd)))
	// gs_sock_close cancels the socket's pending send and receive and takes their completion signals itself, so no
	// event is left for a goroutine that waits in Recv or Send on this socket (another goroutine: Go's net/http and
	// gRPC read in one goroutine and close in another). Wake the waiters: they poll again and get KErrBadHandle.
	// Before this, gRPC's ClientConn.Close hung for ever on a plain TCP connection (waiting for its reader).
	sys.Wake()
	if r < 0 {
		return symErr("close", r)
	}
	return nil
}

func (netdev) SetSockOpt(fd int, level int, opt int, value interface{}) error { return nil }
