//go:build gosym_native

// TLS through the phone's own TLS stack: CSecureSocket over a connected RSocket (runtime/net.cpp), which loads
// ssl.dll. That is the ROM's (SSL 3.0, TLS 1.0) or a replacement (for example sslgo, Go's crypto/tls in
// gotlsd). Use it where the layers should stay the phone's: the certificate check and the TLS version are then
// the system's, not this program's. For Go's own TLS in the program use crypto/tls (gosym README, "TLS").
package symbian

/*
int gs_sock_tls_start(int h, const char *host, int hostLen, const char *alpn, int alpnLen);
int gs_sock_tls_alpn(int h, char *buf, int max);
*/
import "C"

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"gosym/symbian/internal/sys"
)

// TLSConn is a TLS connection through the phone's TLS stack. It implements net.Conn.
type TLSConn struct {
	fd       int
	local    netip.AddrPort
	remote   netip.AddrPort
	alpn     string
	alpnOK   bool // the TLS stack supports gosym's ALPN option
	mu       sync.Mutex
	rdl, wdl time.Time
	closed   bool
	host     string
}

// ErrNoALPN: the phone's TLS stack does not support ALPN (the ROM's ssl.dll); NegotiatedProtocol is then "".
var ErrNoALPN = errors.New("symbian: the TLS stack has no ALPN")

// DialTLS connects to addr ("host:port") over TCP and does a TLS handshake through the phone's TLS stack, with
// serverName for SNI and the certificate's host name check. alpn: protocols to offer (for example "h2",
// "http/1.1"); a stack without ALPN ignores them. Matches http.Transport.DialTLSContext with a closure.
func DialTLS(ctx context.Context, addr, serverName string, alpn []string) (*TLSConn, error) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return nil, err
	}
	if serverName == "" {
		serverName = host
	}
	nd := netdev{}
	ip, err := nd.GetHostByName(host)
	if err != nil {
		return nil, err
	}
	fd, err := nd.Socket(2, 1, 6) // AF_INET, SOCK_STREAM, TCP
	if err != nil {
		return nil, err
	}
	deadline, _ := ctx.Deadline()
	ap := netip.AddrPortFrom(ip, uint16(port))
	ip32, _ := ip4(ip)
	r := int(C.gs_sock_connect(C.int(fd), C.uint(ip32), C.int(port)))
	if _, err := runCtx(ctx, "connect "+ap.String(), fd, r, deadline); err != nil {
		nd.Close(fd)
		return nil, err
	}
	list := strings.Join(alpn, ",")
	var lp *C.char
	if len(list) > 0 {
		lp = (*C.char)(unsafe.Pointer(unsafe.StringData(list)))
	}
	r = int(C.gs_sock_tls_start(C.int(fd), (*C.char)(unsafe.Pointer(unsafe.StringData(serverName))),
		C.int(len(serverName)), lp, C.int(len(list))))
	if _, err := runCtx(ctx, "TLS handshake with "+serverName, fd, r, deadline); err != nil {
		nd.Close(fd)
		return nil, err
	}
	c := &TLSConn{fd: fd, remote: ap, host: serverName}
	var buf [32]byte
	n := int(C.gs_sock_tls_alpn(C.int(fd), (*C.char)(unsafe.Pointer(&buf[0])), C.int(len(buf))))
	c.alpnOK = n >= 0
	if n > 0 {
		c.alpn = string(buf[:n])
	}
	return c, nil
}

// runCtx is run with cancellation by ctx as well as by the deadline.
func runCtx(ctx context.Context, op string, h int, r int, deadline time.Time) (int, error) {
	if r != opPending {
		if r < 0 {
			return 0, symErr(op, r)
		}
		return r, nil
	}
	for {
		r = int(C.gs_net_poll(C.int(h), 0))
		if r != opPending {
			break
		}
		if ctx.Err() != nil || (!deadline.IsZero() && time.Now().After(deadline)) {
			C.gs_net_cancel(C.int(h))
			if ctx.Err() != nil {
				return 0, ctx.Err()
			}
			return 0, os.ErrDeadlineExceeded
		}
		sys.WaitEvent(deadline, ctx.Done()) // the handshake runs in ssl.dll's active objects (gs_idle_wait runs them)
	}
	if r < 0 {
		return 0, symErr(op, r)
	}
	return r, nil
}

// NegotiatedProtocol is the protocol ALPN chose ("h2", "http/1.1"), or "" (no ALPN in the stack, or none chosen).
func (c *TLSConn) NegotiatedProtocol() string { return c.alpn }

// ALPNSupported reports whether the phone's TLS stack supports ALPN (sslgo does; the ROM's ssl.dll does not).
func (c *TLSConn) ALPNSupported() bool { return c.alpnOK }

// ServerName is the name used for SNI and the certificate check.
func (c *TLSConn) ServerName() string { return c.host }

func (c *TLSConn) Read(b []byte) (int, error) {
	c.mu.Lock()
	dl, closed := c.rdl, c.closed
	c.mu.Unlock()
	if closed {
		return 0, net.ErrClosed
	}
	return netdev{}.Recv(c.fd, b, 0, dl)
}

func (c *TLSConn) Write(b []byte) (int, error) {
	c.mu.Lock()
	dl, closed := c.wdl, c.closed
	c.mu.Unlock()
	if closed {
		return 0, net.ErrClosed
	}
	return netdev{}.Send(c.fd, b, 0, dl)
}

func (c *TLSConn) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	c.mu.Unlock()
	return netdev{}.Close(c.fd)
}

func (c *TLSConn) LocalAddr() net.Addr  { return net.TCPAddrFromAddrPort(c.local) }
func (c *TLSConn) RemoteAddr() net.Addr { return net.TCPAddrFromAddrPort(c.remote) }

func (c *TLSConn) SetDeadline(t time.Time) error {
	c.mu.Lock()
	c.rdl, c.wdl = t, t
	c.mu.Unlock()
	return nil
}

func (c *TLSConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	c.rdl = t
	c.mu.Unlock()
	return nil
}

func (c *TLSConn) SetWriteDeadline(t time.Time) error {
	c.mu.Lock()
	c.wdl = t
	c.mu.Unlock()
	return nil
}
