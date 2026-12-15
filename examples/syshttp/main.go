// syshttp: test of gosym's system HTTP transport (http = "system"): net/http through the phone's RHTTPSession.
// syshttp [HOST:PORT]: the PC test server (default 10.0.3.2:8766, work/build/gosym-ws/httpsrv.py).
package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"gosym/symbian"
)

func check(name string, err error, format string, a ...any) {
	if err != nil {
		fmt.Printf("%-7s FAIL %v\n", name, err)
		return
	}
	fmt.Printf("%-7s ok   %s\n", name, fmt.Sprintf(format, a...))
}

func get(url string) (*http.Response, string, error) {
	resp, err := http.Get(url)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return resp, string(b), err
}

func main() {
	host := "10.0.3.2:8766"
	if len(os.Args) > 1 {
		host = os.Args[1]
	}
	base := "http://" + host
	fmt.Printf("system HTTP: %v (%T)\n", symbian.SystemHTTP, http.DefaultTransport)

	t := time.Now()
	resp, body, err := get(base + "/hello")
	if err == nil {
		check("get", nil, "%s %q X-Test=%q cookie=%q in %v", resp.Status, body, resp.Header.Get("X-Test"),
			resp.Header.Get("Set-Cookie"), time.Since(t).Round(time.Millisecond))
	} else {
		check("get", err, "")
	}

	resp, body, err = get(base + "/redir")
	if err == nil {
		check("redir", nil, "%s %q final %s", resp.Status, body, resp.Request.URL.Path)
	} else {
		check("redir", err, "")
	}

	resp, _, err = get(base + "/nothing")
	if err == nil {
		check("404", nil, "%s", resp.Status)
	} else {
		check("404", err, "")
	}

	t = time.Now()
	resp, body, err = get(base + "/big")
	if err == nil {
		bad := -1
		for i := 0; i < len(body); i++ {
			if body[i] != byte(i%251) {
				bad = i
				break
			}
		}
		check("big", nil, "%d bytes (Content-Length %d), first bad byte %d, %v", len(body), resp.ContentLength, bad,
			time.Since(t).Round(time.Millisecond))
	} else {
		check("big", err, "")
	}

	pr, err := http.Post(base+"/post", "text/plain; charset=utf-8", strings.NewReader("hello from the 5800 ö"))
	if err == nil {
		b, _ := io.ReadAll(pr.Body)
		pr.Body.Close()
		check("post", nil, "%s %s", pr.Status, b)
	} else {
		check("post", err, "")
	}

	req, _ := http.NewRequest("GET", base+"/headers", nil)
	req.Header.Set("X-From", "gosym")
	req.Header.Set("Accept", "application/json")
	hr, err := http.DefaultClient.Do(req)
	if err == nil {
		b, _ := io.ReadAll(hr.Body)
		hr.Body.Close()
		check("headers", nil, "%s", b)
	} else {
		check("headers", err, "")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	req, _ = http.NewRequestWithContext(ctx, "GET", base+"/slow", nil)
	t = time.Now()
	_, err = http.DefaultClient.Do(req)
	cancel()
	if err != nil {
		check("timeout", nil, "error as expected after %v: %v", time.Since(t).Round(time.Millisecond), err)
	} else {
		check("timeout", fmt.Errorf("no error"), "")
	}

	t = time.Now()
	resp, body, err = get("https://example.com/")
	if err == nil {
		check("https", nil, "%s, %d bytes in %v", resp.Status, len(body), time.Since(t).Round(time.Millisecond))
	} else {
		check("https", err, "")
	}
	fmt.Println("done")
}
