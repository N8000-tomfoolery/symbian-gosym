#!/usr/bin/env bash
# The PC side of the gonet test, on 127.0.0.1 only (qembian's slirp shows it to the phone as 10.0.3.2):
# HTTP on 8085 (serves /hello.txt), TCP echo on 8086, UDP echo on 8087. Stop with Ctrl-C or SIGTERM.
set -eu
W=$(mktemp -d)
child=
stop() { [ -n "$child" ] && kill -TERM -- "-$child" 2>/dev/null; wait 2>/dev/null; rm -rf "$W"; }
trap stop EXIT
trap 'exit 1' INT TERM
printf 'hello from the PC\n' > "$W/hello.txt"
cd "$W"
# setsid: the servers get their own process group, so stop() can end all of them.
setsid nix shell nixpkgs#python3 nixpkgs#socat -c bash -c '
python3 -m http.server 8085 --bind 127.0.0.1 &
socat TCP4-LISTEN:8086,bind=127.0.0.1,fork,reuseaddr EXEC:cat &
socat UDP4-RECVFROM:8087,bind=127.0.0.1,fork EXEC:cat &
echo "gonet test servers: http 127.0.0.1:8085, tcp echo 8086, udp echo 8087"
wait' &
child=$!
wait "$child"
