# gogrpc: a gRPC client on the 5800

A gosym project with [grpc-go](https://github.com/grpc/grpc-go) v1.82.0: three health checks
(`grpc.health.v1.Health/Check`), then the streaming tests of an own service (`streampb/stream.proto`), against a
gRPC server in plaintext or over TLS through the phone's own TLS stack.
UID3 0xE5800AC7, capability NetworkServices, `tinygo-native`, `nethttp = "go"`, about 1.4 MB.

grpc-go and protobuf-go need small changes for TinyGo; gosym applies them by itself (`../../runtime/modpatches`,
section "gRPC" in `../../README.md`). The project's `go.mod` is a plain one.

```
examples/gogrpc/test-server.sh &                                  # PC: plaintext 127.0.0.1:50051, TLS :50052
./gosym run examples/gogrpc --session sydb-wifi --wait 600                              # plaintext
./gosym run examples/gogrpc --session sydb-wifi --wait 600 -- 10.0.3.2:50052 grpctest.lan   # TLS
```

Needs a qembian session with Wi-Fi (as for `examples/gonet`; answer the connection dialogs). Exit status 1 when a
test failed.

## Stream tests (`stream.go`, `streampb/`)

`streampb/stream.proto` has one method per gRPC call type: `Echo` (unary), `Download` (server streaming), `Upload`
(client streaming), `Chat` (bidirectional). Every chunk carries its sequence number and the CRC-32 of its data, and the
data is a pattern of the sequence number, so each side checks every message (`streampb/chunk.go`). The generated code
is in the tree (`streampb/generate.sh`: protoc-gen-go v1.36.11, protoc-gen-go-grpc v1.5.1). The PC server
implements the service in `server/stream.go` and logs each call with its status, duration and TLS parameters.

| Test | Checks |
|---|---|
| unary 1 KB, 64 KB, 1 MB | the reply is the same chunk |
| server stream 200 x 1 KB, 32 x 128 KB | every chunk in order and correct; time to the first chunk |
| client stream 200 x 1 KB, 32 x 128 KB | the server's count, byte count and CRC over all data |
| bidi ping-pong 50 x 100 B | each reply; round-trip times |
| 4 bidi streams + 1 server stream at once | all of it, on the one connection (HTTP/2 multiplexing) |
| cancel a server stream | `Canceled` right after `cancel()` |
| deadline on a server stream | `DeadlineExceeded` after 1 s |
| error status from the server | code and UTF-8 message arrive (gRPC's trailers) |
| unary after the cancelled streams | the connection still works |

## gRPC and the phone's HTTP stack

gRPC does not use the phone's HTTP framework (gosym's `http = "system"`, gohttp). grpc-go has its own HTTP/2
transport on a `net.Conn` and never calls `net/http`'s client; the program only links gosym's system transport
because grpc-go imports `net/http`. The system transport could not carry gRPC anyway: it reads request bodies
completely before the request starts (no client or bidirectional streaming) and gives HTTP/1.1 responses without
trailers (gRPC's status). Checked on the phone: with gohttp installed and its request feed on, a run of gogrpc left
no record, while a one-line `http.Get` program right after it did (`httpcheck GET ... 200`).

## TLS through the phone's TLS stack (`systls.go`)

`systemTLSOptions(serverName)` gives the dial options: a dialer that makes the connection with `symbian.DialTLS`
(TCP and the handshake in `CSecureSocket` / `ssl.dll`, ALPN `h2`), and transport credentials that hand that
connection to gRPC as a secure one. The certificate check, the roots and the TLS version are then the phone's; the
program has no `crypto/tls` of its own. Per-RPC credentials (tokens) work, because gRPC sees the security level
`PrivacyAndIntegrity`. Copy `systls.go` into your own project.

- With symbian-gotls, a sister project (its `ssl.dll` and `gotlsd.exe` on C:): TLS 1.3, ALPN `h2`, roots
  from `C:\etc\ssl\certs\ca-certificates.crt`. For the test server, put `build/test-certs/ca.pem` there.
- With the ROM's `ssl.dll`: TLS 1.0 only, no ALPN, and the roots of the phone's certificate store. A private CA
  fails with -7548 (`KErrSSLAlertUnknownCA`); gosym's TLS is unattended, so there is no certificate dialog. A server
  for this stack must allow TLS 1.0 with RSA key exchange and must not require ALPN
  (`GRPC_ENFORCE_ALPN_ENABLED=false` in grpc-go).

Go's own TLS in the program (`credentials.NewTLS`, gosym section "TLS") is the other way; not tested with gRPC.

## Results (qembian, 5800 RM-356, 2026-12-16)

All 13 stream tests passed in each setup. TLS: TLS 1.3 TLS_CHACHA20_POLY1305_SHA256 with ALPN `h2` (server log).

| | plaintext | TLS, symbian-gotls | TLS, symbian-gotls + gohttp |
|---|---|---|---|
| health checks | 134 / 4 / 2 ms | 1.43 s (gotlsd start) / 4 / 5 ms | 251 / 447 / 466 ms |
| unary 1 MB echo | 1.8 s | 2.3 s | 2.5 s |
| server stream 4 MB (32 x 128 KB) | 617 ms, 6.6 MB/s | 2.3 s, 1.8 MB/s | 3.0 s, 1.4 MB/s |
| client stream 4 MB | 1.2 s, 3.4 MB/s | 1.9 s, 2.1 MB/s | 3.6 s, 1.1 MB/s |
| server stream 200 x 1 KB | 82 ms | 103 ms | 117 ms |
| ping-pong round trip min / avg / max | 1 / 2 / 28 ms | 2 / 20 / 388 ms | 2 / 5 / 34 ms |
| 4 bidi + 1 server stream at once | 260 ms | 548 ms | 704 ms |
| cancel, deadline, error status | as expected | as expected | as expected |
| `conn.Close()` | 10 ms | 236 ms | 308 ms |

QEMU on a PC, not the phone's ARM11: use the numbers for comparisons only. TLS runs in gotlsd (another process,
over IPC), which costs throughput. gotlsd resumed its TLS session in the third setup (`(resumed)`, 96 ms).

With the ROM's `ssl.dll` and the test CA: the handshake fails with -7548 (unknown CA), as expected (2026-12-15).

gRPC's environment variables (`GRPC_GO_LOG_SEVERITY_LEVEL`, ...) have no effect in a gosym program: the environment
is empty at start and grpc-go reads them in package init. This example sets gRPC's logger in code instead.
