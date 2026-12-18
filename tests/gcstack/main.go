// gcstack: a regression test for gosym's TinyGo patch 6 (goroutine stacks and the GC; README "Memory").
//
// An HTTP/3 client and server (quic-go) in one process over an in-memory packet pair, built for 32-bit ARM with
// gosym's patched TinyGo root and run under qemu-arm (tests/run.sh gcstack). Each new QUIC connection starts and ends
// goroutines. Before the patch, the stale contents of ended goroutines' stacks kept old connections reachable and the
// heap grew by about 0.9 MB per connection; with the patch and gc = "precise" it stays flat.
//
// The first connections can grow the heap without a leak: TinyGo's sync.Pool never drops items, so quic-go's packet
// buffer pool keeps its high-water mark, and that depends on timing (a slow CI runner reached about 520 KB in two
// steps, then stayed flat). So the growth counts from connection `baseline`, and enough connections follow that a
// real leak is far above maxGrowth (README "Tests": without the patch, 1158 KB from connection 2 to 6).
//
// It prints the heap after each connection and ends with PASS or FAIL (exit status 1).
package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
)

const (
	connections = 10
	baseline    = 4         // the growth counts from the heap after this connection (warm-up before it)
	requests    = 3         // per connection
	maxGrowth   = 512 << 10 // allowed heap growth from connection baseline to the last (bytes)
)

// memConn is one end of an in-memory packet pair (a UDP socket for quic-go).
type pkt struct {
	b    []byte
	from net.Addr
}

type memConn struct {
	addr   *net.UDPAddr
	in     chan pkt
	peer   *memConn
	once   sync.Once
	closed chan struct{}
	mu     sync.Mutex
	rdl    time.Time
}

func newPair() (*memConn, *memConn) {
	a := &memConn{addr: &net.UDPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 1111}, in: make(chan pkt, 1024), closed: make(chan struct{})}
	b := &memConn{addr: &net.UDPAddr{IP: net.IPv4(10, 0, 0, 2), Port: 443}, in: make(chan pkt, 1024), closed: make(chan struct{})}
	a.peer, b.peer = b, a
	return a, b
}

func (c *memConn) ReadFrom(b []byte) (int, net.Addr, error) {
	c.mu.Lock()
	dl := c.rdl
	c.mu.Unlock()
	var tc <-chan time.Time
	if !dl.IsZero() {
		t := time.NewTimer(time.Until(dl))
		defer t.Stop()
		tc = t.C
	}
	select {
	case p := <-c.in:
		return copy(b, p.b), p.from, nil
	case <-c.closed:
		return 0, nil, net.ErrClosed
	case <-tc:
		return 0, nil, os.ErrDeadlineExceeded
	}
}

func (c *memConn) WriteTo(b []byte, _ net.Addr) (int, error) {
	p := pkt{b: append([]byte(nil), b...), from: c.addr}
	select {
	case c.peer.in <- p:
	default: // full: drop, as a network would
	}
	return len(b), nil
}

func (c *memConn) Close() error                  { c.once.Do(func() { close(c.closed) }); return nil }
func (c *memConn) LocalAddr() net.Addr           { return c.addr }
func (c *memConn) SetDeadline(t time.Time) error { return c.SetReadDeadline(t) }
func (c *memConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	c.rdl = t
	c.mu.Unlock()
	return nil
}
func (c *memConn) SetWriteDeadline(t time.Time) error { return nil }

// selfSigned makes a certificate for the server (the client does not verify it).
func selfSigned() tls.Certificate {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"}, DNSNames: []string{"test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		panic(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func heap() uint64 {
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return ms.HeapAlloc
}

var body = make([]byte, 126*1024)

func main() {
	cli, srv := newPair()
	ln, err := (&quic.Transport{Conn: srv}).ListenEarly(&tls.Config{Certificates: []tls.Certificate{selfSigned()},
		NextProtos: []string{http3.NextProtoH3}}, nil)
	if err != nil {
		panic(err)
	}
	h3s := &http3.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(body) })}
	go func() {
		if err := h3s.ServeListener(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Println("serve:", err)
		}
	}()
	qt := &quic.Transport{Conn: cli}
	var after []uint64
	for round := 1; round <= connections; round++ {
		t := &http3.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
			Dial: func(ctx context.Context, addr string, tlsCfg *tls.Config, cfg *quic.Config) (*quic.Conn, error) {
				return qt.DialEarly(ctx, srv.addr, tlsCfg, cfg)
			},
		}
		c := &http.Client{Transport: t}
		for i := 0; i < requests; i++ {
			r, err := c.Get("https://test/")
			if err != nil {
				fmt.Println("FAIL: get:", err)
				os.Exit(1)
			}
			io.Copy(io.Discard, r.Body)
			r.Body.Close()
		}
		t.Close()
		time.Sleep(200 * time.Millisecond)
		h := heap()
		after = append(after, h)
		fmt.Printf("connection %d: heap %d KB, goroutines %d\n", round, h/1024, runtime.NumGoroutine())
	}
	growth := int64(after[len(after)-1]) - int64(after[baseline-1])
	if growth > maxGrowth {
		fmt.Printf("FAIL: the heap grew %d KB from connection %d to %d (allowed %d KB)\n", growth/1024, baseline, connections, maxGrowth/1024)
		os.Exit(1)
	}
	size, deepest, _ := taskStackStats()
	fmt.Printf("goroutine stacks: %d of %d bytes used at most (HTTP/3 client and server, QUIC, TLS 1.3)\n", deepest, size)
	fmt.Printf("PASS: heap growth %d KB from connection %d to %d (allowed %d KB)\n", growth/1024, baseline, connections, maxGrowth/1024)
}
