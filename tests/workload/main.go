// workload: timings of TLS and its crypto primitives, JSON and an HTTP request over in-process pipes, and the
// deepest goroutine stack use after each part (gosym README "Goroutine stacks" and "TLS speed").
//
//	workload [-count] [prim|tls|json|http|all]...     default all; -count: fixed runs (instruction counts)
package main

import (
	"bufio"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mlkem"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	_ "embed"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"runtime"
	"time"

	"golang.org/x/crypto/chacha20poly1305"
	"gosym/symbian"
)

//go:embed testkey-rsa2048.pem
var rsaPEM []byte

// fixed: -count, every item runs exactly its n times (for instruction counts: the same work in every build).
var fixed bool

// timeIt runs f until 3 s or n runs have passed (with -count: exactly n runs) and prints the time per run.
func timeIt(name string, n int, f func()) {
	f() // warm up (lazy tables)
	t0 := time.Now()
	runs := 0
	for runs < n && (fixed || time.Since(t0) < 3*time.Second) {
		f()
		runs++
	}
	d := time.Since(t0) / time.Duration(runs)
	fmt.Printf("workload %-34s %8.2f ms (%d runs)\n", name+":", float64(d.Microseconds())/1000, runs)
}

func stacks(after string) {
	size, max, live := symbian.StackStats()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	fmt.Printf("workload stack after %-6s %d of %d bytes used at most, %d goroutines live; GC: %d collections, heap %d KB\n",
		after+":", max, size, live, m.NumGC, m.HeapSys/1024)
}

func must(err error) {
	if err != nil {
		fmt.Println("workload:", err)
		os.Exit(1)
	}
}

func prim() {
	msg := sha256.Sum256([]byte("workload"))
	timeIt("x25519 keygen+ecdh", 50, func() {
		k, _ := ecdh.X25519().GenerateKey(rand.Reader)
		p, _ := ecdh.X25519().GenerateKey(rand.Reader)
		k.ECDH(p.PublicKey())
	})
	timeIt("p256 keygen+ecdh", 50, func() {
		k, _ := ecdh.P256().GenerateKey(rand.Reader)
		p, _ := ecdh.P256().GenerateKey(rand.Reader)
		k.ECDH(p.PublicKey())
	})
	timeIt("mlkem768 keygen+encaps+decaps", 50, func() {
		dk, _ := mlkem.GenerateKey768()
		_, ct := dk.EncapsulationKey().Encapsulate()
		dk.Decapsulate(ct)
	})
	ek, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	sig, _ := ecdsa.SignASN1(rand.Reader, ek, msg[:])
	timeIt("ecdsa p256 sign", 50, func() { ecdsa.SignASN1(rand.Reader, ek, msg[:]) })
	timeIt("ecdsa p256 verify", 50, func() {
		if !ecdsa.VerifyASN1(&ek.PublicKey, msg[:], sig) {
			panic("verify")
		}
	})
	rk := rsaKey()
	rsig, _ := rsa.SignPSS(rand.Reader, rk, crypto.SHA256, msg[:], nil)
	timeIt("rsa2048 sign", 10, func() { rsa.SignPSS(rand.Reader, rk, crypto.SHA256, msg[:], nil) })
	timeIt("rsa2048 verify", 50, func() { must(rsa.VerifyPSS(&rk.PublicKey, crypto.SHA256, msg[:], rsig, nil)) })
	buf := make([]byte, 256*1024)
	timeIt("sha256 256 KB", 20, func() { sha256.Sum256(buf) })
	key := make([]byte, 32)
	b, _ := aes.NewCipher(key[:16])
	g, _ := cipher.NewGCM(b)
	nonce := make([]byte, 12)
	out := make([]byte, 0, len(buf)+16)
	timeIt("aes128-gcm seal 256 KB", 20, func() { g.Seal(out[:0], nonce, buf, nil) })
	c, _ := chacha20poly1305.New(key)
	timeIt("chacha20-poly1305 seal 256 KB", 20, func() { c.Seal(out[:0], nonce, buf, nil) })
}

func rsaKey() *rsa.PrivateKey {
	blk, _ := pem.Decode(rsaPEM)
	k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	must(err)
	return k.(*rsa.PrivateKey)
}

func cert(key crypto.Signer) tls.Certificate {
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "workload"},
		DNSNames: []string{"workload"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	must(err)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// handshake runs one TLS handshake over a pipe, both sides in this process.
func handshake(srv, cli *tls.Config) {
	a, b := net.Pipe()
	done := make(chan error, 1)
	// the server writes one byte after the handshake and the client reads it: a TLS 1.3 client takes the session
	// ticket (for resumption) only when it reads after the handshake
	go func() {
		s := tls.Server(a, srv)
		err := s.Handshake()
		if err == nil {
			_, err = s.Write([]byte{1})
		}
		done <- err
	}()
	c := tls.Client(b, cli)
	must(c.Handshake())
	one := make([]byte, 1)
	_, err := io.ReadFull(c, one)
	must(err)
	must(<-done)
	// the pipe ends, not the TLS conns: tls.Conn.Close waits up to 5 s to write close_notify, which nobody reads here
	a.Close()
	b.Close()
}

func tlsBench() {
	ek, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ec, rc := cert(ek), cert(rsaKey())
	pool := x509.NewCertPool()
	for _, c := range []tls.Certificate{ec, rc} {
		x, _ := x509.ParseCertificate(c.Certificate[0])
		pool.AddCert(x)
	}
	srv := func(c tls.Certificate) *tls.Config { return &tls.Config{Certificates: []tls.Certificate{c}} }
	cli := func(curves ...tls.CurveID) *tls.Config {
		return &tls.Config{RootCAs: pool, ServerName: "workload", CurvePreferences: curves}
	}
	timeIt("tls1.3 default curves ecdsa (both sides)", 20, func() { handshake(srv(ec), cli()) })
	timeIt("tls1.3 x25519 ecdsa (both sides)", 20, func() { handshake(srv(ec), cli(tls.X25519)) })
	timeIt("tls1.3 p256 ecdsa (both sides)", 20, func() { handshake(srv(ec), cli(tls.CurveP256)) })
	timeIt("tls1.3 x25519 rsa2048 (both sides)", 10, func() { handshake(srv(rc), cli(tls.X25519)) })
	c12 := cli(tls.X25519)
	c12.MaxVersion = tls.VersionTLS12
	timeIt("tls1.2 x25519 ecdsa (both sides)", 20, func() { handshake(srv(ec), c12) })
	cr := cli(tls.X25519)
	cr.ClientSessionCache = tls.NewLRUClientSessionCache(4)
	s := srv(ec)
	handshake(s, cr)
	timeIt("tls1.3 resumed (both sides)", 20, func() { handshake(s, cr) })
}

type item struct {
	ID    int               `json:"id"`
	Name  string            `json:"name"`
	State string            `json:"state"`
	Attrs map[string]any    `json:"attributes"`
	Tags  []string          `json:"tags"`
	Extra map[string]string `json:"extra,omitempty"`
}

func jsonBench() {
	var items []item
	for i := 0; i < 200; i++ {
		items = append(items, item{ID: i, Name: fmt.Sprintf("sensor.%d", i), State: "21.5",
			Attrs: map[string]any{"unit": "°C", "friendly_name": "Room", "value": 21.5 + float64(i)},
			Tags:  []string{"a", "b"}})
	}
	data, _ := json.Marshal(items)
	timeIt(fmt.Sprintf("json marshal %d KB", len(data)/1024), 20, func() { json.Marshal(items) })
	timeIt(fmt.Sprintf("json unmarshal %d KB", len(data)/1024), 20, func() {
		var out []item
		must(json.Unmarshal(data, &out))
	})
	timeIt(fmt.Sprintf("json unmarshal any %d KB", len(data)/1024), 20, func() {
		var out []any
		must(json.Unmarshal(data, &out))
	})
}

// pipeListener hands out the server ends of pipes.
type pipeListener chan net.Conn

func (l pipeListener) Accept() (net.Conn, error) {
	c, ok := <-l
	if !ok {
		return nil, net.ErrClosed
	}
	return c, nil
}
func (l pipeListener) Close() error   { return nil }
func (l pipeListener) Addr() net.Addr { return &net.TCPAddr{} }

func httpBench() {
	l := make(pipeListener)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"path": r.URL.Path, "ok": true})
	})
	go http.Serve(l, mux)
	// TinyGo's net/http ReadResponse needs the request (Go's accepts nil)
	req, err := http.NewRequest("GET", "http://workload/api/states", nil)
	must(err)
	timeIt("http request (server over a pipe)", 50, func() {
		a, b := net.Pipe()
		l <- a
		go io.WriteString(b, "GET /api/states HTTP/1.1\r\nHost: workload\r\nConnection: close\r\n\r\n")
		resp, err := http.ReadResponse(bufio.NewReader(b), req)
		must(err)
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		b.Close()
	})
}

func main() {
	parts := os.Args[1:]
	if len(parts) > 0 && parts[0] == "-count" {
		fixed, parts = true, parts[1:]
	}
	if len(parts) == 0 || parts[0] == "all" {
		parts = []string{"prim", "tls", "json", "http"}
	}
	stacks("start")
	for _, p := range parts {
		switch p {
		case "prim":
			prim()
		case "tls":
			tlsBench()
		case "json":
			jsonBench()
		case "http":
			httpBench()
		default:
			fmt.Println("workload: unknown part", p)
			continue
		}
		stacks(p)
	}
}
