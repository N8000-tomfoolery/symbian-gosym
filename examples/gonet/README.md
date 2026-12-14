# gonet: network test of gosym's native backend

A gosym project (`../../README.md`, section "Networking") that tests TinyGo's `net` and `net/http` on the 5800:
the connection start with the access point query, DNS, an HTTP GET, TCP and UDP echo, listen/accept on the phone
with a client goroutine, and a read deadline. UID3 0xE5800A92, capability NetworkServices, `tinygo-native`.

## Run in qembian (Wi-Fi ROM)

```
examples/gonet/test-servers.sh &                                  # PC side: 127.0.0.1:8085/8086/8087
# a qembian session "sydb-gosymnet" whose ROM has Wi-Fi (qembian's emulated WLAN, open network "qembian-open")
./gosym run examples/gonet --session sydb-gosymnet --wait 300
```

While it runs, answer the phone's dialogs (in the qembian checkout, `S="... tools/sydb/sydb.py --session build/sydb-gosymnet"`):

1. "Select connection: Search for WLAN": `$S key ok`
2. "Create WLAN connection in offline mode?": `$S tap 40 608` (Yes)
3. "Select WLAN network": `$S key down down ok` ("qembian-open")

`$S ui` shows which dialog is up. With `iap = 1` in `gosym.toml` step 1 does not appear; steps 2 and 3 still do,
because IAP 1 is "Easy WLAN".

Expected output (2026-12-14):

```
netup  ok IAP 1 in 35.832s
dns    ok example.com -> 172.66.147.243
http   ok 200 OK "hello from the PC\n" in 22ms
tcp    ok echo "ping from the 5800"
udp    ok echo "udp 5800"
listen ok got "hello listener" from 127.0.0.1:37078 (client: sent)
deadl  ok read timed out
done, IAP 1
```

The `netup` time is the time spent in the dialogs. `gonet HOST` uses another PC address (a real phone on the LAN).
