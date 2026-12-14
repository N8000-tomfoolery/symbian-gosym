// gotls: Go's own crypto/tls on the 5800 (gosym native backend), over the Symbian network driver.
//
//	gotls [HOST [URL]]   HOST: the PC as the phone sees it (default 10.0.3.2); URL: an HTTPS URL on the internet
//	                     (default https://example.com/).
//
// Trusted roots: Go's default on Linux, /etc/ssl/certs/ca-certificates.crt, which is C:\etc\ssl\certs\ on the phone
// (examples/gotls/README.md). The PC side: examples/gotls/test-servers.sh (TLS 1.3 on 4433, TLS 1.2 on 4432, test CA).
package main

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"gosym/symbian"
)

func main() {
	host, url := "10.0.3.2", "https://example.com/"
	if len(os.Args) > 1 {
		host = os.Args[1]
	}
	if len(os.Args) > 2 {
		url = os.Args[2]
	}
	t := time.Now()
	pool, err := x509.SystemCertPool()
	if err != nil {
		fmt.Println("roots  FAIL", err)
		return
	}
	fmt.Printf("roots  ok %d ms (/etc/ssl/certs/ca-certificates.crt)\n", time.Since(t).Milliseconds())
	iap, err := symbian.NetUp()
	if err != nil {
		fmt.Println("netup  FAIL", err)
		return
	}
	fmt.Println("netup  ok IAP", iap)

	for _, p := range []struct {
		port string
		ver  string
	}{{"4433", "TLS 1.3"}, {"4432", "TLS 1.2"}} {
		raw, err := net.Dial("tcp", host+":"+p.port)
		if err != nil {
			fmt.Printf("%s FAIL dial %v\n", p.ver, err)
			continue
		}
		c := tls.Client(raw, &tls.Config{RootCAs: pool, ServerName: "tlstest.lan"})
		t := time.Now()
		if err := c.Handshake(); err != nil {
			fmt.Printf("%s FAIL handshake %v\n", p.ver, err)
			c.Close()
			continue
		}
		hs := time.Since(t)
		st := c.ConnectionState()
		fmt.Fprintf(c, "GET / HTTP/1.0\r\n\r\n")
		r := bufio.NewReader(c)
		status, _ := r.ReadString('\n')
		proto := ""
		for {
			line, err := r.ReadString('\n')
			if strings.Contains(line, "Protocol") || strings.Contains(line, "Cipher") {
				proto += strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, "New, "), "<pre>")) + "; "
			}
			if err != nil {
				break
			}
		}
		c.Close()
		fmt.Printf("%s ok handshake %d ms, %s %s, server: %s %s\n", p.ver, hs.Milliseconds(),
			tls.VersionName(st.Version), tls.CipherSuiteName(st.CipherSuite), strings.TrimSpace(status), proto)
	}

	// net/http with the default roots, to a real internet server (qembian: through slirp's NAT).
	t = time.Now()
	resp, err := http.Get(url)
	if err != nil {
		fmt.Println("https  FAIL", url, err)
	} else {
		n, _ := io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		fmt.Printf("https  ok %s %s, %d bytes in %d ms\n", url, resp.Status, n, time.Since(t).Milliseconds())
	}
	symbian.Log("gotls done")
	fmt.Println("done")
}
