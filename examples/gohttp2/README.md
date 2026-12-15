# gohttp2: HTTP/2 and connection reuse with Go's own net/http

A gosym project with `nethttp = "go"` (`../../README.md`, section "HTTP/2"): three `GET`s to one URL with one
`http.Client`. The first request opens the connection (TCP, TLS 1.3, ALPN `h2`); the others reuse it.
UID3 0xE5800A98, capability NetworkServices, `tinygo-native`, about 1.3 MB.

```
./gosym run examples/gohttp2 --session sydb-gosymnet --wait 300 -- https://www.google.com/
```

Needs a qembian session with WLAN and a root bundle on the phone, as for `examples/gotls`; answer the connection
dialogs as for `examples/gonet`.

Result (qembian, 2026-12-15; the first request includes the access point dialogs):

```
get 0: HTTP/2.0 200 OK 90220 bytes in 20.908s
get 1: HTTP/2.0 200 OK 90065 bytes in 121ms
get 2: HTTP/2.0 200 OK 90326 bytes in 129ms
```

A self-hosted HTTPS server behind a Let's Encrypt certificate: `HTTP/2.0 200 OK`, then 76 ms and 324 ms on the reused
connection.
