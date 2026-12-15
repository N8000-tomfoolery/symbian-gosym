// gohttp2: Go's own net/http on the 5800 (gosym.toml nethttp = "go"): three GETs to one URL. The first opens
// the connection (TLS, ALPN h2); the others reuse it. Run: ./gosym run examples/gohttp2 -- https://host/ (qembian
// with WLAN; roots in C:\etc\ssl\certs\ca-certificates.crt, see examples/gotls).
package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	_ "gosym/symbian"
)

func main() {
	url := "https://www.google.com/"
	if len(os.Args) > 1 {
		url = os.Args[1]
	}
	c := &http.Client{Timeout: 60 * time.Second}
	for i := 0; i < 3; i++ {
		t := time.Now()
		r, err := c.Get(url)
		if err != nil {
			fmt.Println("get FAIL", err)
			return
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		fmt.Printf("get %d: %s %s %d bytes in %v\n", i, r.Proto, r.Status, len(b), time.Since(t))
	}
}
