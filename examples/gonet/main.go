// gonet: the network test of gosym's native backend (TinyGo net on RConnection/RSocket).
//
//	gonet [HOST]   HOST: the PC as the phone sees it (default 10.0.3.2, qembian's slirp address of the host).
//
// The PC side (examples/gonet/README.md): an HTTP server on port 8085 with /hello.txt, a TCP echo server on 8086
// and a UDP echo server on 8087.
package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"gosym/symbian"
)

func check(name string, err error) bool {
	if err != nil {
		fmt.Printf("%-6s FAIL %v\n", name, err)
		return false
	}
	return true
}

func main() {
	host := "10.0.3.2"
	if len(os.Args) > 1 {
		host = os.Args[1]
	}
	t0 := time.Now()
	iap, err := symbian.NetUp()
	if check("netup", err) {
		fmt.Printf("netup  ok IAP %d in %v\n", iap, time.Since(t0).Round(time.Millisecond))
	}

	// DNS (qembian: slirp's DNS 10.0.3.3 asks the PC's resolver).
	if a, err := net.ResolveTCPAddr("tcp", "example.com:80"); check("dns", err) {
		fmt.Println("dns    ok example.com ->", a.IP)
	}

	// HTTP GET.
	t0 = time.Now()
	if resp, err := http.Get("http://" + host + ":8085/hello.txt"); check("http", err) {
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if check("http", err) {
			fmt.Printf("http   ok %s %q in %v\n", resp.Status, body, time.Since(t0).Round(time.Millisecond))
		}
	}

	// TCP echo, with a read deadline.
	if c, err := net.Dial("tcp", host+":8086"); check("tcp", err) {
		msg := []byte("ping from the 5800")
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		_, err := c.Write(msg)
		buf := make([]byte, 64)
		n := 0
		for err == nil && n < len(msg) {
			var k int
			k, err = c.Read(buf[n:])
			n += k
		}
		if check("tcp", err) {
			fmt.Printf("tcp    ok echo %q\n", buf[:n])
		}
		c.Close()
	}

	// UDP echo.
	if c, err := net.Dial("udp", host+":8087"); check("udp", err) {
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		_, err := c.Write([]byte("udp 5800"))
		buf := make([]byte, 64)
		n := 0
		if err == nil {
			n, err = c.Read(buf)
		}
		if check("udp", err) {
			fmt.Printf("udp    ok echo %q\n", buf[:n])
		}
		c.Close()
	}

	// Listen and accept on the phone, the client in a second goroutine.
	if l, err := net.Listen("tcp", ":8099"); check("listen", err) {
		done := make(chan string)
		go func() {
			c, err := net.Dial("tcp", "127.0.0.1:8099")
			if err != nil {
				done <- "dial: " + err.Error()
				return
			}
			c.Write([]byte("hello listener"))
			c.Close()
			done <- "sent"
		}()
		if c, err := l.Accept(); check("listen", err) {
			b, err := io.ReadAll(c)
			c.Close()
			if check("listen", err) {
				fmt.Printf("listen ok got %q from %v (client: %s)\n", b, c.RemoteAddr(), <-done)
			}
		}
		l.Close()
	}

	// Timeout: nothing listens on port 1 of the PC... use a read deadline on a silent server instead:
	// the TCP echo server only answers what it gets, so reading without writing must time out.
	if c, err := net.Dial("tcp", host+":8086"); check("deadl", err) {
		c.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		_, err := c.Read(make([]byte, 8))
		if ne, ok := err.(net.Error); ok && ne.Timeout() || os.IsTimeout(err) {
			fmt.Println("deadl  ok read timed out")
		} else {
			fmt.Println("deadl  FAIL expected a time-out, got", err)
		}
		c.Close()
	}
	symbian.Log("gonet done")
	fmt.Println("done, IAP", symbian.IAP())
}
