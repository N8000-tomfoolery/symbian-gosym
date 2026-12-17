// phonebench: CPU benchmarks for the real 5800, as an app with a menu icon (no command line needed). It times
// integer, memory, float, crypto and TLS work, shows the results and appends them to C:\Data\gobench\<name>.txt
// (MTP: phone/gobench). Build variants of it (tests/phonebench/variants.sh) to compare code generation options
// in clock time on the phone (gosym README "Speed on the real 5800").
package main

import (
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
	"encoding/pem"
	"fmt"
	"io"
	"math"
	"math/big"
	"net"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"

	"golang.org/x/crypto/chacha20poly1305"
	"gosym/symbian"
	"gosym/symbian/apps"
	"gosym/symbian/ui"
)

//go:embed testkey-rsa2048.pem
var rsaPEM []byte

const (
	batches  = 5
	batchDur = 300 * time.Millisecond
	outDir   = `C:\Data\gobench`
)

var out strings.Builder

func logf(format string, a ...any) {
	s := fmt.Sprintf(format, a...)
	out.WriteString(s)
	fmt.Print(s)
}

// timeIt runs f in batches of at least batchDur and reports the time per run: the fastest batch (the least
// disturbed by other threads) and the median.
func timeIt(name string, f func()) {
	runtime.GC()
	memlog("before " + name)
	f() // warm up (lazy tables)
	memlog("warm " + name)
	per := make([]float64, 0, batches)
	runs := 0
	for b := 0; b < batches; b++ {
		t0 := time.Now()
		k := 0
		for k == 0 || time.Since(t0) < batchDur {
			f()
			k++
		}
		runs += k
		per = append(per, float64(time.Since(t0).Microseconds())/1000/float64(k))
	}
	sort.Float64s(per)
	logf("%-30s %10.3f %10.3f ms %6d\n", name, per[0], per[len(per)/2], runs)
}

// memlog writes the heap state to the debug log only (not to the results).
func memlog(at string) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	fmt.Printf("mem %s: inuse %d KB, sys %d KB, GC %d\n", at, m.HeapInuse/1024, m.HeapSys/1024, m.NumGC)
}

//go:noinline
func fib(n int) int {
	if n < 2 {
		return n
	}
	return fib(n-1) + fib(n-2)
}

// rt is set at run time, so that the compiler cannot fold the float work away.
var rt = struct {
	seed float64
	n    int
}{}

//go:noinline
func floatLoop(n int) float64 {
	s := rt.seed
	for i := 0; i < n; i++ {
		s = s*1.0000001 + math.Sqrt(float64(i)) - float64(float32(s)/3)
	}
	return s
}

func matmul(n int, a, b, c []float64) {
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			s := 0.0
			for k := 0; k < n; k++ {
				s += a[i*n+k] * b[k*n+j]
			}
			c[i*n+j] = s
		}
	}
}

var sink int
var fsink float64

func basic() {
	timeIt("fib(25)", func() { sink = fib(num2(25)) })
	buf := make([]byte, 1<<20)
	timeIt("sha256 1 MB", func() { s := sha256.Sum256(buf); sink = int(s[0]) })
	timeIt("map 10k inserts+lookups", func() {
		m := map[int]int{}
		for i := 0; i < 10000; i++ {
			m[i*7] = i
		}
		t := 0
		for i := 0; i < 10000; i++ {
			t += m[i*7]
		}
		sink = t
	})
	src := make([]int, 50000)
	x := uint32(1)
	for i := range src {
		x = x*1664525 + 1013904223
		src[i] = int(x >> 1)
	}
	dst := make([]int, len(src))
	timeIt("sort 50k ints", func() { copy(dst, src); sort.Ints(dst) })
	timeIt("alloc 10k small objects", func() {
		var keep [][]byte
		for i := 0; i < 10000; i++ {
			keep = append(keep, make([]byte, 16+i%64))
		}
		sink = len(keep)
	})
	timeIt("copy 1 MB", func() { copy(buf[:len(buf)/2], buf[len(buf)/2:]); sink = int(buf[0]) })
	timeIt("float loop 20k", func() { fsink = floatLoop(rt.n) })
	n := 48
	a, b, c := make([]float64, n*n), make([]float64, n*n), make([]float64, n*n)
	for i := range a {
		a[i], b[i] = float64(i%17)/7, float64(i%13)/3
	}
	timeIt("matmul 48x48 float64", func() { matmul(n, a, b, c); fsink = c[7] })
}

//go:noinline
func num2(x int) int { return x }

func rsaKey() *rsa.PrivateKey {
	blk, _ := pem.Decode(rsaPEM)
	k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	must(err)
	return k.(*rsa.PrivateKey)
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func cryptoBench() {
	msg := sha256.Sum256([]byte("phonebench"))
	timeIt("x25519 keygen+ecdh", func() {
		k, _ := ecdh.X25519().GenerateKey(rand.Reader)
		p, _ := ecdh.X25519().GenerateKey(rand.Reader)
		k.ECDH(p.PublicKey())
	})
	timeIt("p256 keygen+ecdh", func() {
		k, _ := ecdh.P256().GenerateKey(rand.Reader)
		p, _ := ecdh.P256().GenerateKey(rand.Reader)
		k.ECDH(p.PublicKey())
	})
	timeIt("mlkem768 keygen+enc+dec", func() {
		dk, _ := mlkem.GenerateKey768()
		_, ct := dk.EncapsulationKey().Encapsulate()
		dk.Decapsulate(ct)
	})
	ek, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	sig, _ := ecdsa.SignASN1(rand.Reader, ek, msg[:])
	timeIt("ecdsa p256 verify", func() {
		if !ecdsa.VerifyASN1(&ek.PublicKey, msg[:], sig) {
			panic("verify")
		}
	})
	rk := rsaKey()
	rsig, _ := rsa.SignPSS(rand.Reader, rk, crypto.SHA256, msg[:], nil)
	timeIt("rsa2048 verify", func() { must(rsa.VerifyPSS(&rk.PublicKey, crypto.SHA256, msg[:], rsig, nil)) })
	timeIt("rsa2048 sign", func() { rsa.SignPSS(rand.Reader, rk, crypto.SHA256, msg[:], nil) })
	buf := make([]byte, 64*1024)
	key := make([]byte, 32)
	bc, _ := aes.NewCipher(key[:16])
	g, _ := cipher.NewGCM(bc)
	nonce := make([]byte, 12)
	o := make([]byte, 0, len(buf)+16)
	timeIt("aes128-gcm seal 64 KB", func() { g.Seal(o[:0], nonce, buf, nil) })
	cc, _ := chacha20poly1305.New(key)
	timeIt("chacha20-poly1305 seal 64 KB", func() { cc.Seal(o[:0], nonce, buf, nil) })
}

func cert(key crypto.Signer) tls.Certificate {
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "phonebench"},
		DNSNames: []string{"phonebench"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	must(err)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// handshake runs one TLS handshake over a pipe, both sides in this process (as tests/workload).
func handshake(srv, cli *tls.Config) {
	a, b := net.Pipe()
	done := make(chan error, 1)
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
	a.Close()
	b.Close()
}

func tlsBench() {
	ek, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ec := cert(ek)
	pool := x509.NewCertPool()
	x, _ := x509.ParseCertificate(ec.Certificate[0])
	pool.AddCert(x)
	srv := &tls.Config{Certificates: []tls.Certificate{ec}}
	cli := func(curves ...tls.CurveID) *tls.Config {
		return &tls.Config{RootCAs: pool, ServerName: "phonebench", CurvePreferences: curves}
	}
	timeIt("tls1.3 default (mlkem) both", func() { handshake(srv, cli()) })
	timeIt("tls1.3 x25519 both", func() { handshake(srv, cli(tls.X25519)) })
	cr := cli(tls.X25519)
	cr.ClientSessionCache = tls.NewLRUClientSessionCache(4)
	handshake(srv, cr)
	timeIt("tls1.3 resumed both", func() { handshake(srv, cr) })
}

func run() {
	rt.seed, rt.n = 0.5, 20000
	if time.Now().Year() < 1990 { // never: only so that the values are not constants
		rt.seed, rt.n = 1, 1
	}
	name := appName
	t0 := time.Now()
	logf("phonebench %s (%s) %s\n", name, variant, t0.Format("2006-01-02 15:04:05"))
	logf("%s\n", symbian.Toolchain())
	logf("%-30s %10s %10s    %6s\n", "item", "min", "median", "runs")
	basic()
	cryptoBench()
	tlsBench()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	logf("total %.1f s, GC %d, heap %d KB\n\n", time.Since(t0).Seconds(), m.NumGC, m.HeapSys/1024)
	os.MkdirAll(outDir, 0o755)
	f, err := os.OpenFile(outDir+`\`+name+".txt", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		logf("write: %v\n", err)
		return
	}
	f.WriteString(out.String())
	f.Close()
	logf("written to %s\\%s.txt\n", outDir, name)
}

// chainNext starts the next variant of the chain (variants.sh: base, tune, opts, soft) when this one is in it. The
// file C:\Data\gobench\rounds holds how many more times the whole chain runs (a number; absent: once). One launch
// from the menu then measures every variant, also with the screen locked.
func chainNext() bool {
	i := -1
	for k, u := range chain {
		if u == selfUID {
			i = k
		}
	}
	if i < 0 {
		return false
	}
	if i == len(chain)-1 {
		b, err := os.ReadFile(outDir + `\rounds`)
		n := 0
		if err == nil {
			fmt.Sscan(strings.TrimSpace(string(b)), &n)
		}
		if n <= 1 {
			os.Remove(outDir + `\rounds`)
			return false
		}
		os.WriteFile(outDir+`\rounds`, []byte(fmt.Sprint(n-1)), 0o644)
		i = -1
	}
	time.Sleep(2 * time.Second) // let the system settle between variants
	if err := apps.Start(chain[i+1], ""); err != nil {
		logf("chain: %v\n", err)
		return false
	}
	return true
}

func main() {
	ui.Run(func(app *ui.App) error {
		app.SetTitle("phonebench " + variant)
		app.SetText("running, about 2 minutes ...")
		done := make(chan struct{})
		go func() {
			defer close(done)
			run()
			app.SetText(out.String())
			if chainNext() {
				app.Quit()
			}
		}()
		for ev := range app.Events() {
			if ev.Kind == ui.Exit {
				return nil
			}
		}
		<-done
		return nil
	})
}
