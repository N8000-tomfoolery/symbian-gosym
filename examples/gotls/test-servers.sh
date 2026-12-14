#!/usr/bin/env bash
# The PC side of the gotls / sslgo tests, on 127.0.0.1 only (10.0.3.2 for the phone in qembian): a throwaway test CA,
# a certificate for tlstest.lan and 10.0.3.2, and openssl s_server -www with TLS 1.3 only on 4433 and TLS 1.2 only
# on 4432. Writes the root bundle for the phone (the PC's Mozilla roots + the test CA) to ROOTS (default
# ./gotls-roots.pem). Stop with Ctrl-C or SIGTERM: the servers and the CA files are removed.
set -eu
ROOTS=$(readlink -f "${1:-gotls-roots.pem}")
W=$(mktemp -d)
child=
stop() { [ -n "$child" ] && kill -TERM -- "-$child" 2>/dev/null; wait 2>/dev/null; rm -rf "$W"; }
trap stop EXIT
trap 'exit 1' INT TERM
cd "$W"
# setsid: the servers get their own process group, so stop() can end all of them.
setsid nix shell nixpkgs#openssl -c bash -c '
set -eu
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 2 -subj "/CN=gotls test CA" \
  -keyout ca.key -out ca.pem 2>/dev/null
openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj "/CN=tlstest.lan" -keyout srv.key -out srv.csr 2>/dev/null
printf "subjectAltName=DNS:tlstest.lan,IP:10.0.3.2\n" > ext.cnf
openssl x509 -req -in srv.csr -CA ca.pem -CAkey ca.key -CAcreateserial -days 2 -extfile ext.cnf -out srv.pem 2>/dev/null
cat /etc/ssl/certs/ca-certificates.crt ca.pem > "$1"
echo "roots for the phone: $1 ($(grep -c "BEGIN CERT" "$1") certificates)"
openssl s_server -www -accept 127.0.0.1:4433 -tls1_3 -cert srv.pem -key srv.key -quiet &
openssl s_server -www -accept 127.0.0.1:4432 -tls1_2 -cert srv.pem -key srv.key -quiet &
echo "gotls test servers: TLS 1.3 127.0.0.1:4433, TLS 1.2 127.0.0.1:4432"
wait' _ "$ROOTS" &
child=$!
wait "$child"
