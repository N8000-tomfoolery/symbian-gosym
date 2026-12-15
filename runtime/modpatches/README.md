# Module patches

Some Go modules use parts of Go that TinyGo (gosym's native backend) does not have. For those, gosym keeps small
patches here and applies them to the build automatically:

- `modules.tsv`: module path, exact version, patch file.
- When a native build (`gosym build`, `compile`, `run`, `test --arm`, `host`) has a listed module version in its
  module graph (`go list -m all`), gosym copies that version from the module cache to
  `~/.cache/gosym/mods/MODULE@VERSION-HASH`, applies the patch (`git apply -p1`) and builds against the copy.
  It does this with a go.mod copy that has `replace` lines added (`build/gosym/modpatch.mod`, passed as
  `GOFLAGS=-modfile=...`). The project's own `go.mod` and `go.sum` do not change.
- A module that the project already replaces is left alone.
- A version that is not listed builds without a patch, so use the listed versions (`go get MODULE@VERSION`).
- The patches change TinyGo builds only. Each patch starts with a short list of what it changes and why.

| Module | Version | Why |
|---|---|---|
| google.golang.org/grpc | v1.82.0 | TinyGo's `net`: no `Dialer.Control`, `UnixConn`, `IPConn`, `SRV`, `LookupSRV`, `LookupTXT`, `DNSError`; no `runtime/pprof` labels. The DNS resolver does A records only. |
| google.golang.org/protobuf | v1.36.11 | TinyGo's `reflect`: no `NewAt` (panic text `unimplemented: reflect.New()`), no `Type.MethodByName`. |

grpc v1.85 and later need Go 1.26; gosym's TinyGo (0.41) is built on Go 1.25. To add a version: make the patch
with `diff -ruN` between the module cache copy and a patched copy (paths `a/...`, `b/...`), add a line to
`modules.tsv`, and check it with `gosym compile examples/gogrpc` and, for runtime behaviour, a test under
`qemu-arm` or in qembian (section "gRPC" in `../../README.md`).
