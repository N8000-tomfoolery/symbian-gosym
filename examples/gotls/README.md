# gotls: Go's crypto/tls on the 5800

A gosym project (`../../README.md`, section "TLS") that runs Go's own `crypto/tls` on the phone with the native
backend, over the Symbian network driver: TLS 1.3 and TLS 1.2 handshakes with certificate verification against a
test server on the PC, then `http.Get` to a real HTTPS site with Mozilla's root certificates.
UID3 0xE5800A93, capability NetworkServices, `tinygo-native`.

## Run in qembian (Wi-Fi ROM)

```
examples/gotls/test-servers.sh /tmp/gotls-roots.pem &       # test CA, TLS 1.3 on :4433, TLS 1.2 on :4432 (127.0.0.1)
# a qembian session "sydb-gosymnet" whose ROM has Wi-Fi (qembian's emulated WLAN, open network "qembian-open")
```

Put the root bundle where Go looks on Linux, `/etc/ssl/certs/ca-certificates.crt`, which is `C:\etc\ssl\certs\` on
the phone (in the qembian checkout, `S="... tools/sydb/sydb.py --session build/sydb-gosymnet"`):

```
$S mkdir 'C:\etc'; $S mkdir 'C:\etc\ssl'; $S mkdir 'C:\etc\ssl\certs'
$S push /tmp/gotls-roots.pem 'C:\etc\ssl\certs\ca-certificates.crt'
./gosym run examples/gotls --session sydb-gosymnet --wait 600
```

Answer the connection dialogs as for `examples/gonet` (README there). Expected output (2026-12-14):

```
roots  ok 126 ms (/etc/ssl/certs/ca-certificates.crt)
netup  ok IAP 1
TLS 1.3 ok handshake 191 ms, TLS 1.3 TLS_CHACHA20_POLY1305_SHA256, server: HTTP/1.0 200 ok ...
TLS 1.2 ok handshake 53 ms, TLS 1.2 TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305_SHA256, server: HTTP/1.0 200 ok ...
https  ok https://example.com/ 200 OK, 577 bytes in 283 ms
done
```

`gosym log: linux syscall 217 -> ENOSYS` is expected: Go also tries to list `/etc/ssl/certs` (`getdents64`).
The times are from QEMU, not the phone's ARM11.
