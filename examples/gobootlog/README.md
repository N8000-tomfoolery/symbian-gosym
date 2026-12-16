# gobootlog: a Go kernel extension

`kind = "kext"`: the kernel starts this Go program at boot from the ROM's extension chain (`DECLARE_STANDARD_EXTENSION`
in `runtime/kernel/kglue.cpp`); it is also a driver (`DECLARE_EXTENSION_LDD`) that clients open by its name. It records
every process start and end and every thread start from then on, with the tick count. `../gokern/client` reads it:
`gosym run examples/gokern/client -- bootlog`.

Putting it into a ROM (qembian, the 5800): `gosym build examples/gobootlog` also writes the stand-in file
`epoc32/release/armv5/udeb/_syborg_gobootlog.ldd` in qembian's epocroot; the 5800 model has the stand-in `gobootlog`
(kind `kext-ldd`, `baseport = true`) in ROM variant `gosym-kext` only:

```
cd $QEMBIAN && python3 tools/device.py build nokia-5800-rm356@60.0.003 --variant gosym-kext
# -> hybrid-gosym-kext.img (+ kernel-side-gosym-kext.img); the default ROM does not change
```

Without the ROM, `gosym install` copies it to `C:\sys\bin` and it runs as a plain driver from its first load.
