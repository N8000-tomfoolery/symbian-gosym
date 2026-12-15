# syshttp: test of the system HTTP transport

A gosym project (`../../README.md`, section "System HTTP") that tests `http = "system"`: `net/http` through the phone's
HTTP framework (`RHTTPSession`), and through gohttpd when symbian-gohttp is installed. UID3 0xE5800AC0, capability
NetworkServices, `tinygo-native`.

Checks: GET with response headers, a redirect that Go's client follows, a 404, a 300 KB body (compared byte for
byte), a POST with a UTF-8 body, request headers, a 2 s context deadline on a request that takes 5 s, and HTTPS to
example.com.

## Run in qembian (Wi-Fi ROM)

```
nix shell nixpkgs#python3 -c python3 -I examples/syshttp/test-server.py &    # PC side: 127.0.0.1:8766
./gosym run examples/syshttp --session sydb-gosymnet --wait 300
```

The session needs the 5800 ROM variant `wlan-hostbridge` with the host bridge (the parent project's
`work/emulation/WLAN-5800.md`). Answer the WLAN dialogs as for `examples/gonet` (README there). For the gohttp path,
first copy symbian-gohttp and symbian-gotls with a root bundle onto the phone (their READMEs, "Install").

Expected output with gohttp and symbian-gotls (qembian, 2026-12-15; the first request includes the WLAN dialogs):

```
system HTTP: true (*symbian.HTTPTransport)
get     ok   200 OK "hello from the PC\n" X-Test="a" cookie="k=v; Path=/" in 10.918s
redir   ok   200 OK "hello from the PC\n" final /hello
404     ok   404 Not Found
big     ok   300000 bytes (Content-Length 300000), first bad byte -1, 142ms
post    ok   200 OK {"len": 22, "ctype": "text/plain; charset=utf-8", "body": "hello from the 5800 ö"}
headers ok   {"Host": "10.0.3.2:8766", "User-Agent": "Go-http-client/1.1 3gpp-gba gohttp/0.1 (...)", ...}
timeout ok   error as expected after 2.007s: Get "http://10.0.3.2:8766/slow": context deadline exceeded
https   ok   200 OK, 577 bytes in 1.753s
done
```

Without gohttp (the ROM's stack) the same, except `https FAIL ... TLS handshake failure (...) (-7540)`.
