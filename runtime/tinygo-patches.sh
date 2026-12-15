#!/usr/bin/env bash
# gosym: changes to TinyGo's sources in gosym's private TinyGo root (the gosym script, tinygo_root).
#   tinygo-patches.sh ROOT_SRC GOROOT GOSYM_RUNTIME [NETHTTP]
# ROOT_SRC is a symlink copy of TinyGo's src; a patched file is first made a real file. Each patch checks that it
# applied, so a TinyGo update that moves the code fails the build instead of silently losing the patch.
set -euo pipefail
src=$1 goroot=$2 rt=$3 nethttp=${4:-tinygo}
fail() { echo "tinygo-patches.sh: $*" >&2; exit 1; }
own() { cp --remove-destination "$(readlink -f "$1")" "$1"; chmod u+w "$1"; }

# 1. Go's real crypto/tls instead of TinyGo's netdev stub. A real directory of file links: TinyGo's GOROOT merge
#    treats a directory symlink as a file. cache.go needs sync.Map.CompareAndSwap, which TinyGo lacks.
rm -rf "$src/crypto/tls"
cp -rs "$goroot/src/crypto/tls" "$src/crypto/tls"
chmod -R u+w "$src/crypto/tls"   # cp -rs keeps the store's read-only directories
rm "$src/crypto/tls/cache.go"
cp "$rt/tls-cache.go" "$src/crypto/tls/cache.go"

# 2. A list of all live goroutines for gdb (gdb/gosym.py: info goroutines). TinyGo keeps none: a goroutine
#    that waits on a channel is only reachable from the channel. The stack scheduler (task_stack.go) links each new
#    task into internal/task.allTasks and unlinks it when it exits.
f=$src/internal/task/task.go
own "$f"
perl -0pi -e 's{(type Task struct \{\n(?:\s*//[^\n]*\n)*\s*Next \*Task\n)}{$1\n\t// gosym: all live goroutines (internal/task.allTasks), for gdb.\n\tAllNext, AllPrev *Task\n}' "$f"
grep -q 'AllNext, AllPrev \*Task' "$f" || fail "task.go: Task.Next not found"

f=$src/internal/task/task_stack.go
own "$f"
perl -0pi -e 's{(\tt := &Task\{\}\n\tt\.state\.initialize\(fn, args, stackSize\)\n)(\tscheduleTask\(t\))}{$1\tt.AllNext = allTasks\n\tif allTasks != nil {\n\t\tallTasks.AllPrev = t\n\t}\n\tallTasks = t\n$2}' "$f"
perl -0pi -e 's{(func taskExit\(\) \{\n(?:\s*//[^\n]*\n)*)(\tPause\(\))}{$1\tif t := Current(); t != nil {\n\t\tif t.AllPrev != nil {\n\t\t\tt.AllPrev.AllNext = t.AllNext\n\t\t} else {\n\t\t\tallTasks = t.AllNext\n\t\t}\n\t\tif t.AllNext != nil {\n\t\t\tt.AllNext.AllPrev = t.AllPrev\n\t\t}\n\t}\n$2}' "$f"
printf '\n// gosym: the list of all live goroutines (head), for gdb.\nvar allTasks *Task\n' >> "$f"
grep -q 'allTasks = t$' "$f" || fail "task_stack.go: start() not found"
grep -q 'allTasks = t.AllNext' "$f" || fail "task_stack.go: taskExit() not found"

# 3. nethttp = "go" (gosym.toml): Go's own net/http instead of TinyGo's reduced copy. TinyGo's lacks HTTP/2 (no
#    h2_bundle.go) and much of http.Transport (golang.org/x/net/http2 does not build against it). Go's runs on
#    TinyGo's netdev net package; it needs concurrent send and receive on a socket (runtime/net.cpp has them).
if [ "$nethttp" = go ]; then
  rm -rf "$src/net/http"
  cp -rs "$goroot/src/net/http" "$src/net/http"
  chmod -R u+w "$src/net/http"
  [ -e "$src/net/http/h2_bundle.go" ] || fail "net/http: h2_bundle.go missing in $goroot"
fi

# 4. Unconnected UDP in TinyGo's net (ListenUDP, ReadFrom, WriteTo, the Msg variants, Set*Buffer) for netdevs
#    with SendTo/RecvFrom (gosym's Symbian netdev; runtime/udpsock_gosym.go). quic-go (HTTP/3) needs them.
cp "$rt/udpsock_gosym.go" "$src/net/udpsock_gosym.go"
f=$src/net/udpsock.go
own "$f"
perl -0pi -e 's{return 0, nil, errors\.New\("ReadFrom not implemented"\)}{n, a, err := c.gosymReadFrom(b)\n\tif a == nil {\n\t\treturn n, nil, err\n\t}\n\treturn n, a, err}' "$f"
perl -0pi -e 's{\terr = errors\.New\("ReadMsgUDP not implemented"\)\n\treturn}{\tn, addr, err = c.gosymReadFrom(b)\n\treturn}' "$f"
perl -0pi -e 's{return 0, errors\.New\("WriteTo not implemented"\)}{return c.gosymWriteTo(b, addr)}' "$f"
perl -0pi -e 's{return 0, 0, errors\.New\("WriteMsgUDP not implemented"\)}{if addr == nil {\n\t\tn, err = c.gosymWriteTo(b, nil)\n\t\treturn n, 0, err\n\t}\n\tn, err = c.gosymWriteTo(b, addr)\n\treturn n, 0, err}' "$f"
for m in gosymReadFrom gosymWriteTo; do grep -q "$m" "$f" || fail "udpsock.go: $m not patched in"; done
[ "$(grep -c 'not implemented' "$f")" = 1 ] || fail "udpsock.go: unexpected 'not implemented' left (only SyscallConn should stay)"

# 5. runtime.NumGoroutine counts the live goroutines (TinyGo's returns 1): the list of patch 2.
printf '\n// gosym: the number of live goroutines (runtime.NumGoroutine).\nfunc NumTasks() int {\n\tn := 0\n\tfor t := allTasks; t != nil; t = t.AllNext {\n\t\tn++\n\t}\n\treturn n\n}\n' >> "$src/internal/task/task_stack.go"
f=$src/runtime/debug.go
own "$f"
perl -0pi -e 's{func NumGoroutine\(\) int \{\n\treturn 1\n\}}{func NumGoroutine() int {\n\treturn task.NumTasks()\n}}' "$f"
perl -0pi -e 's{\Apackage runtime\n}{package runtime\n\nimport "internal/task"\n}' "$f"
grep -q 'return task.NumTasks()' "$f" || fail "runtime/debug.go: NumGoroutine not patched"

