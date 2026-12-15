// gohttp3: HTTP/3 (quic-go) on the 5800: three GETs to one URL over one QUIC connection. UDP through gosym's
// Symbian netdev (net.ListenUDP), QUIC's TLS 1.3 in this process (crypto/tls's QUIC API).
package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
	_ "gosym/symbian"
)

func main() {
	url := "https://cloudflare-quic.com/"
	if len(os.Args) > 1 {
		url = os.Args[len(os.Args)-1]
	}
	udp, err := net.ListenUDP("udp", nil)
	if err != nil {
		fmt.Println("listen FAIL", err)
		return
	}
	// A plain PacketConn: quic-go's basic path (no SyscallConn, no socket options).
	qt := &quic.Transport{Conn: struct{ net.PacketConn }{udp}}
	h3 := &http3.Transport{
		Dial: func(ctx context.Context, addr string, tlsCfg *tls.Config, cfg *quic.Config) (*quic.Conn, error) {
			ua, err := net.ResolveUDPAddr("udp", addr)
			if err != nil {
				return nil, err
			}
			return qt.DialEarly(ctx, ua, tlsCfg, cfg)
		},
	}
	c := &http.Client{Transport: h3, Timeout: 60 * time.Second}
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
