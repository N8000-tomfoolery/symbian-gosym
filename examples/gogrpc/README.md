# gogrpc: a gRPC client on the 5800

A gosym project with [grpc-go](https://github.com/grpc/grpc-go) v1.82.0: three health checks
(`grpc.health.v1.Health/Check`) to a gRPC server, in plaintext or over TLS through the phone's own TLS stack.
UID3 0xE5800AC7, capability NetworkServices, `tinygo-native`, `nethttp = "go"`, about 1.4 MB.

grpc-go and protobuf-go need small changes for TinyGo; gosym applies them by itself (`../../runtime/modpatches`,
section "gRPC" in `../../README.md`). The project's `go.mod` is a plain one.

```
examples/gogrpc/test-server.sh &                                  # PC: plaintext 127.0.0.1:50051, TLS :50052
./gosym run examples/gogrpc --session sydb-wifi --wait 300                              # plaintext
./gosym run examples/gogrpc --session sydb-wifi --wait 300 -- 10.0.3.2:50052 grpctest.lan   # TLS
```

Needs a qembian session with Wi-Fi (as for `examples/gonet`; answer the connection dialogs).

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

## Results (qembian, 5800 RM-356, 2026-12-15)

Plaintext:

```
network up, IAP 1 in 13.924s
gRPC to 10.0.3.2:50051 (plaintext)
Check: SERVING in 329ms
Check: SERVING in 13ms
Check: SERVING in 122ms
done
```

TLS through symbian-gotls (`-- 10.0.3.2:50052 grpctest.lan`; server log for each call:
`TLS 1.3 TLS_CHACHA20_POLY1305_SHA256 alpn=h2 sni=grpctest.lan`):

```
gRPC to 10.0.3.2:50052 (TLS through the phone's TLS stack, server name grpctest.lan)
gotlsd: session 1 "grpctest.lan": TLS 1.3 TLS_CHACHA20_POLY1305_SHA256 in 134 ms
Check: SERVING in 1.37s          (includes gotlsd's start)
Check: SERVING in 17ms
Check: SERVING in 11ms
done
```

With the ROM's `ssl.dll` and the test CA: the handshake fails with -7548 (unknown CA), as expected.

`conn.Close()` (deferred) returns at once since gosym's fix of `netdev.Close`; before it, the plaintext run never
ended (gosym README, section "gRPC").

gRPC's environment variables (`GRPC_GO_LOG_SEVERITY_LEVEL`, ...) have no effect in a gosym program: the environment
is empty at start and grpc-go reads them in package init. This example sets gRPC's logger in code instead.
