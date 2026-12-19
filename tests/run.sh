#!/usr/bin/env bash
# gosym's checks that need no S60 SDK, GCCE, 5800 ROM or phone: what CI runs (.forgejo/workflows/ci.yaml), and what
# to run before a push. Tools come from nixpkgs (as the gosym script gets them); Nix is the only requirement.
#
#   tests/run.sh [SUITE...]      default: all suites, in this order
#
#   lint      bash -n and shellcheck (errors only) of the scripts; gofmt of all Go files
#   unit      go vet and go test of the Go packages (desktop build: the stand-ins), go vet for wasip1; go vet of every project
#   arm       the packages' tests again as TinyGo binaries for 32-bit ARM under qemu-arm (gosym test --arm)
#   compile   gosym compile of every project: TinyGo with gosym's patches to an ARM object (native), or wasm2c
#   host      the wasm backend end to end on the PC: examples/gowasm through wasm2c and gcc, run
#   gcstack   the GC regression test for patch 6 under qemu-arm (tests/gcstack)
#   phone     (not in the default run, not in CI) the packages' tests that need Symbian, in qembian
#             (gosym test --phone): needs QEMBIAN (and SYMDEV_ENV, OPENC_EPOCROOT); session: GOSYM_TEST_SESSION
#
# Each suite prints "== SUITE: ok" or "== SUITE: FAILED"; the exit status is 1 when one failed.
set -uo pipefail
G=$(cd "$(dirname "$(readlink -f "$0")")/.." && pwd)
cd "$G"

nixpath() {   # store path of a nixpkgs package, built on first use (as in the gosym script)
  local p; p=$(nix eval --raw "nixpkgs#$1.outPath") || return 1
  [ -e "$p" ] || nix build --no-link "nixpkgs#$1" >/dev/null || return 1
  echo "$p"
}
GO=$(nixpath go)/bin/go || exit 1
PROJECTS=$(ls -d examples/*/ examples/*/client/ tools/*/ tools/*/driver/ tools/godbg/testprog/ tools/gocrash/testcrash/ tests/vfp/ tests/heap/ tests/workload/ tests/phonebench/ tests/files/ 2>/dev/null | sed 's|/$||' |
  while read -r d; do [ -f "$d/gosym.toml" ] && echo "$d"; done)   # gosym projects only (tools/insncount is not one)

lint() {
  local sc f bad=0
  sc=$(nixpath shellcheck)/bin/shellcheck || return 1
  for f in gosym runtime/*.sh runtime/kernel/*.sh tests/*.sh examples/*/*.sh; do
    [ -f "$f" ] || continue
    bash -n "$f" || { echo "bash -n: $f"; bad=1; }
    "$sc" -S error -x "$f" || bad=1
  done
  f=$(find go runtime examples tools tests -name '*.go' -not -path '*/build/*' -print0 | xargs -0 "$(dirname "$GO")/gofmt" -l 2>&1)
  [ -z "$f" ] || { echo "gofmt: these files need gofmt -w:"; echo "$f"; bad=1; }
  return $bad
}

unit() {
  local d bad=0
  (cd go/symbian && "$GO" vet ./... && "$GO" test ./...) || bad=1
  (cd go/symbian && GOOS=wasip1 GOARCH=wasm "$GO" vet ./...) || { echo "go vet failed for wasip1 (the wasm backends)"; bad=1; }
  # host tools of the projects (PC programs with their own module): vet and test
  for d in tools/*/report; do
    (cd "$d" && "$GO" vet ./... && "$GO" test ./...) || { echo "go vet or test failed in $d"; bad=1; }
  done
  for d in $PROJECTS tests/gcstack; do
    # -composites=false: small value types such as ui.Row{"title", "detail"} are fine unkeyed in programs
    (cd "$d" && "$GO" vet -composites=false ./...) || { echo "go vet failed in $d"; bad=1; }
  done
  return $bad
}

arm() {
  ./gosym test go/symbian --arm
}

compile() {
  local d bad=0
  for d in $PROJECTS; do
    ./gosym compile "$d" || { echo "gosym compile failed: $d"; bad=1; }
  done
  ./gosym compile examples/gowasm --compiler tinygo || bad=1
  return $bad
}

host() {
  local out
  out=$(./gosym host examples/gowasm --compiler tinygo -- x "y z" 2>&1) || { echo "$out"; return 1; }
  echo "$out" | grep -v '^gosym:'
  echo "$out" | grep -q '^args: \["gowasm" "x" "y z"\]' && echo "$out" | grep -q '^done'
}

gcstack() {
  local tg go root qemu out=$G/tests/gcstack/build
  tg=$(nixpath tinygo) && go=$(nixpath go) && qemu=$(nixpath qemu) || return 1
  root=$(./gosym tinygoroot --nethttp go) || return 1
  mkdir -p "$out"
  (cd tests/gcstack && PATH=$tg/bin:$go/bin:$PATH TINYGOROOT=$root GOOS=linux GOARCH=arm GOARM=5 \
    tinygo build -gc=precise -scheduler=tasks -stack-size=64KB -o "$out/gcstack" .) || return 1
  timeout 900 "$qemu/bin/qemu-arm" "$out/gcstack"
}

phone() {
  local p bad=0
  for p in property ipc metrics proc; do
    ./gosym test "go/symbian/$p" --phone --session "${GOSYM_TEST_SESSION:-sydb-gosym}" --wait 180 || bad=1
  done
  return $bad
}

SUITES=("$@"); [ ${#SUITES[@]} -gt 0 ] || SUITES=(lint unit arm compile host gcstack)
echo "gosym tests: $("$GO" version | cut -d' ' -f3), $(nix eval --raw nixpkgs#tinygo.version 2>/dev/null | sed 's/^/tinygo /')"
failed=()
for s in "${SUITES[@]}"; do
  case $s in lint|unit|arm|compile|host|gcstack|phone) ;; *) echo "unknown suite $s"; exit 2;; esac
  echo "== $s"
  t=$(date +%s)
  if "$s"; then echo "== $s: ok ($(( $(date +%s) - t )) s)"; else echo "== $s: FAILED ($(( $(date +%s) - t )) s)"; failed+=("$s"); fi
done
[ ${#failed[@]} -eq 0 ] || { echo "failed: ${failed[*]}"; exit 1; }
echo "all passed: ${SUITES[*]}"
