# gohttp3: HTTP/3 on the 5800

A gosym project (`../../README.md`, section "UDP and HTTP/3") that does three `GET`s over HTTP/3 with
[quic-go](https://github.com/quic-go/quic-go): UDP through the Symbian netdev (`net.ListenUDP`, unconnected
sockets), QUIC's TLS 1.3 in the program (Go's `crypto/tls`; QUIC cannot use the phone's `CSecureSocket`).
UID3 0xE5800A99, NetworkServices, `tinygo-native`, `nethttp = "go"`, about 1.7 MB.

quic-go gets a plain `net.PacketConn` (a wrapper without `SyscallConn`): its basic path, no socket options.

```
./gosym run examples/gohttp3 --session sydb-gosymnet --wait 300 -- https://cloudflare-quic.com/
```

Needs a qembian session with WLAN and the root bundle on the phone (as `examples/gotls`). Result (qembian,
2026-12-15):

```
get 0: HTTP/3.0 200 OK 125959 bytes in 4.672s      (QUIC handshake; with the access point dialogs)
get 1: HTTP/3.0 200 OK 125959 bytes in 132ms       (the same QUIC connection)
get 2: HTTP/3.0 200 OK 125959 bytes in 117ms
```
