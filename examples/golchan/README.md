# golchan: a kernel driver in Go with Symbian's logical channel model

A logical device driver (`gosym.toml`: `kind = "ldd"`, `kchannel = "logical"`) whose channels follow
`DLogicalChannel`: clients use plain `RBusLogicalChannel` calls. Model, API and rules: `../../README.md`, section
"Logical channels". `client/` (C++ in `client/symbian/client.cpp`) tests each part and prints one line per check.

| Devices | `GoLChan` (device 0), `GoLChan.Two` (device 1) and `GoLChan.Spare` (device 2), version 2.1.0, units 0 and 1 (unit 1 is refused), info allowed |
|---|---|

| DoControl | Does |
|---|---|
| 0 | a1 `const TDesC8*`, a2 `TDes8*`: a1 in upper case (DesRead, DesWrite) |
| 1 | returns a1 + 1 |
| 2 | a1: two TUint32, a2: a TInt, in client memory: their sum (RawRead, RawWrite) |
| 3 | a1: an address: RawRead of 4 bytes there (KErrBadDescriptor for a kernel or unmapped address) |
| 4 | a1 `TDes8*`: length * 65536 + maximum length |
| 5 | device * 1000 + unit * 100 + length of the channel's info |
| 6 | needs TCB (`kernel.Require`) |
| 7, 8 | a2 `TDes8*`: 32 bytes with and without `KTruncateToMaxLength` |
| 9 | a2 `TDes8*`: message counters |
| 10 | a1, a2 `const TDesC8*`: renames logical device a1 to a2 (`kernel.OpenObject`, `SetObjectName`); needs WriteDeviceData |
| 11 | a2 `TDes8*`: the client thread's full name |
| 12, 13 | take the name `GoLChan.Two` over with the spare device `GoLChan.Spare`, and give it back; need WriteDeviceData |

| DoRequest | Does |
|---|---|
| 0 | a1 ms, a2 `TDes8*`: after that time "done <ms>" goes to a2, then KErrNone (taken request, completed from a goroutine) |
| 1 | completes only on `DoCancel(1 << 1)` or at Close: KErrCancel |
| 2 | Go fails it without taking it: KErrArgument |
| 3 | needs TCB (`kernel.RequireRequest`) |

```
gosym build examples/golchan && gosym install examples/golchan
gosym build examples/golchan/client
gosym run examples/golchan/client        # ends with "golchan tests: 0 failures"
```

A loaded driver stays until the phone restarts: restart the qembian session after a new build.

`goclient/` runs the same checks from Go with `gosym/symbian/kdriver`'s `LogicalChannel` (RBusLogicalChannel for Go
programs; README "Client side"), plus goroutines that run while a DoRequest waits:

```
gosym build examples/golchan/goclient && gosym run examples/golchan/goclient   # "golchan Go client: 0 failures"
```
