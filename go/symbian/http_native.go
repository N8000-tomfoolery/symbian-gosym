//go:build gosym_native && gosym_syshttp

package symbian

/*
int gs_http_start(int net, const char *method, int mlen, const char *url, int ulen, const char *hdrs, int hlen,
                  const void *body, int blen);
int gs_http_state(int id);
int gs_http_head(int id, int *status, void *buf, int max);
int gs_http_read(int id, void *buf, int max);
void gs_http_close(int id);
void gs_http_reset(int net);
*/
import "C"

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"gosym/symbian/internal/sys"
)

// SystemHTTP is true when this program sends net/http requests through the phone's HTTP framework (gosym.toml
// http = "system", the default, and the program uses net/http).
const SystemHTTP = true

// HTTPTransport is an http.RoundTripper on the phone's own HTTP framework (RHTTPSession, runtime/httpglue.cpp), the
// HTTP stack of the stock browser. With symbian-gohttp installed the requests go through gohttpd (one connection
// pool for all apps, HTTP/2, modern TLS through symbian-gotls); without it through the ROM's HTTP/1.1 handler and
// the phone's own TLS.
//
// With gosym.toml http = "system" (the default) it is http.DefaultTransport, so http.Get, http.DefaultClient and
// every http.Client without its own Transport use it. A program that needs Go's own stack (its own TLS settings, a
// proxy, HTTP/3) gives its client an &http.Transport{} or sets http = "go".
//
// Differences from Go's http.Transport:
//   - Request bodies are read completely before the request starts.
//   - No connection upgrades (101, WebSocket): the framework cannot hand over the connection. WebSocket libraries
//     that dial on their own (gorilla/websocket, gobwas/ws) are not affected; coder/websocket needs an
//     http.Client with Go's own Transport.
//   - The phone's TLS decides which certificates are trusted (no TLSClientConfig); an untrusted one fails the request.
//   - Response.Proto is always HTTP/1.1 (the framework does not tell).
//   - The body must be closed: an unclosed one keeps one of 16 transaction slots.
type HTTPTransport struct {
	// Network is the network (access point) the requests go over; nil: Default().
	Network *Network
}

func init() { http.DefaultTransport = &HTTPTransport{} }

// ErrHTTPUpgrade: the system HTTP stack cannot upgrade a connection (WebSocket).
var ErrHTTPUpgrade = errors.New("symbian: the system HTTP stack cannot upgrade connections (WebSocket): use a client with Go's own http.Transport, or a WebSocket library that dials itself")

// Header fields the framework writes itself, or that make no sense through it.
var httpSkip = map[string]bool{
	"Host": true, "Content-Length": true, "Connection": true, "Transfer-Encoding": true, "Keep-Alive": true,
	"Proxy-Connection": true, "Te": true, "Trailer": true, "Upgrade": true,
}

const (
	httpStateSent    = 0
	httpStateHeaders = 1
	httpStateDone    = 2
)

func (t *HTTPTransport) network() *Network {
	if t.Network != nil {
		return t.Network
	}
	return Default()
}

// RoundTrip implements http.RoundTripper.
func (t *HTTPTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL == nil || (req.URL.Scheme != "http" && req.URL.Scheme != "https") {
		closeBody(req)
		return nil, errors.New("symbian: unsupported protocol scheme for the system HTTP stack: " + req.URL.Scheme)
	}
	if strings.EqualFold(req.Header.Get("Connection"), "upgrade") || req.Header.Get("Upgrade") != "" {
		closeBody(req)
		return nil, ErrHTTPUpgrade
	}
	var body []byte
	if req.Body != nil && req.Body != http.NoBody {
		b, err := io.ReadAll(req.Body)
		req.Body.Close()
		if err != nil {
			return nil, err
		}
		body = b
	}
	method := req.Method
	if method == "" {
		method = http.MethodGet
	}
	var hdr strings.Builder
	for k, vs := range req.Header {
		if httpSkip[http.CanonicalHeaderKey(k)] {
			continue
		}
		hdr.WriteString(k)
		hdr.WriteString(": ")
		hdr.WriteString(strings.Join(vs, ", "))
		hdr.WriteString("\r\n")
	}
	if req.Header.Get("User-Agent") == "" {
		hdr.WriteString("User-Agent: Go-http-client/1.1\r\n")
	}
	if body != nil && req.Header.Get("Content-Type") == "" {
		hdr.WriteString("Content-Type: application/octet-stream\r\n")
	}
	ctx := req.Context()
	nw := t.network()
	url := req.URL.String()
	for attempt := 0; ; attempt++ {
		resp, err := t.try(ctx, nw, req, method, url, hdr.String(), body)
		var se *Error
		if err != nil && attempt == 0 && errors.As(err, &se) && se.Code == errNotReady {
			// The connection went down under the session (a network change): a new connection on the same access
			// point, a new session, and once more (as net_native.go does for sockets).
			if rerr := nw.reconnect(); rerr != nil {
				return nil, err
			}
			C.gs_http_reset(C.int(nw.n))
			continue
		}
		return resp, err
	}
}

func closeBody(req *http.Request) {
	if req.Body != nil {
		req.Body.Close()
	}
}

func (t *HTTPTransport) try(ctx context.Context, nw *Network, req *http.Request, method, url, hdrs string,
	body []byte) (*http.Response, error) {
	if _, err := nw.Up(); err != nil {
		return nil, err
	}
	mp, ml := cstrOf(method)
	up, ul := cstrOf(url)
	hp, hl := cstrOf(hdrs)
	var bp unsafe.Pointer
	if len(body) > 0 {
		bp = unsafe.Pointer(&body[0])
	}
	id := int(C.gs_http_start(C.int(nw.n), mp, ml, up, ul, hp, hl, bp, C.int(len(body))))
	runtime.KeepAlive(method)
	runtime.KeepAlive(url)
	runtime.KeepAlive(hdrs)
	runtime.KeepAlive(body)
	if id < 0 {
		return nil, symErr(method+" "+url, id)
	}
	// Wait for the response headers.
	for {
		st := int(C.gs_http_state(C.int(id)))
		if st < 0 {
			C.gs_http_close(C.int(id))
			return nil, symErr(method+" "+url, st)
		}
		if st != httpStateSent {
			break
		}
		if err := waitCtx(ctx); err != nil {
			C.gs_http_close(C.int(id))
			return nil, err
		}
	}
	var status C.int
	buf := make([]byte, 4096)
	n := int(C.gs_http_head(C.int(id), &status, unsafe.Pointer(&buf[0]), C.int(len(buf))))
	if n > len(buf) {
		buf = make([]byte, n)
		n = int(C.gs_http_head(C.int(id), &status, unsafe.Pointer(&buf[0]), C.int(len(buf))))
	}
	if n < 0 {
		C.gs_http_close(C.int(id))
		return nil, symErr(method+" "+url, n)
	}
	reason, header := parseHead(buf[:n])
	code := int(status)
	if reason == "" {
		reason = http.StatusText(code)
	}
	resp := &http.Response{
		Status:        strconv.Itoa(code) + " " + reason,
		StatusCode:    code,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        header,
		ContentLength: -1,
		Request:       req,
	}
	if cl := header.Get("Content-Length"); cl != "" {
		if v, err := strconv.ParseInt(cl, 10, 64); err == nil && v >= 0 {
			resp.ContentLength = v
		}
	}
	resp.Body = &httpBody{id: id, ctx: ctx}
	if method == http.MethodHead {
		resp.Body.Close()
		resp.Body = http.NoBody
	}
	return resp, nil
}

func cstrOf(s string) (*C.char, C.int) {
	if len(s) == 0 {
		return nil, 0
	}
	return (*C.char)(unsafe.Pointer(unsafe.StringData(s))), C.int(len(s))
}

// waitCtx waits for the next event of the program, or the end of ctx.
func waitCtx(ctx context.Context) error {
	deadline, _ := ctx.Deadline()
	if !deadline.IsZero() && !time.Now().Before(deadline) {
		return context.DeadlineExceeded
	}
	sys.WaitEvent(deadline, ctx.Done())
	return ctx.Err()
}

// parseHead reads httpglue.cpp's head: "reason\n" then "Name: value\r\n" lines.
func parseHead(b []byte) (string, http.Header) {
	h := http.Header{}
	reason, rest, _ := bytes.Cut(b, []byte("\n"))
	for len(rest) > 0 {
		var line []byte
		line, rest, _ = bytes.Cut(rest, []byte("\r\n"))
		name, value, ok := bytes.Cut(line, []byte(":"))
		if !ok || len(name) == 0 {
			continue
		}
		h.Add(string(name), strings.TrimSpace(string(value)))
	}
	return string(reason), h
}

// httpBody reads a response body from httpglue.cpp.
type httpBody struct {
	id     int
	ctx    context.Context
	mu     sync.Mutex
	closed bool
	err    error
}

func (b *httpBody) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for {
		b.mu.Lock()
		if b.closed {
			b.mu.Unlock()
			if b.err != nil {
				return 0, b.err
			}
			return 0, errors.New("symbian: read on a closed response body")
		}
		n := int(C.gs_http_read(C.int(b.id), unsafe.Pointer(&p[0]), C.int(len(p))))
		b.mu.Unlock()
		switch {
		case n > 0:
			return n, nil
		case n == -25: // KErrEof: the whole body was read
			b.finish(io.EOF)
			return 0, io.EOF
		case n < 0:
			err := symErr("read HTTP response", n)
			b.finish(err)
			return 0, err
		}
		if err := waitCtx(b.ctx); err != nil {
			b.finish(err)
			return 0, err
		}
	}
}

// finish ends the transaction and keeps err for later reads.
func (b *httpBody) finish(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.closed {
		b.closed = true
		b.err = err
		C.gs_http_close(C.int(b.id))
	}
}

func (b *httpBody) Close() error {
	b.finish(errors.New("symbian: read on a closed response body"))
	return nil
}
