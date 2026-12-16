#!/usr/bin/env bash
# The PC side of examples/gogrpc, on 127.0.0.1 only (qembian's slirp shows it to the phone as 10.0.3.2): gRPC servers
# with the health and Stream services, plaintext on 50051 and TLS on 50052. Makes a test CA and a server certificate
# (grpctest.lan, IP 10.0.3.2) in build/test-certs on the first run; the phone's TLS stack must trust
# build/test-certs/ca.pem (README.md).
# Stop with Ctrl-C.
set -eu
cd "$(dirname "$0")"
D=build/test-certs
if [ ! -f "$D/server.pem" ]; then
  mkdir -p "$D"
  nix shell nixpkgs#openssl -c sh -c "
    set -e
    openssl req -x509 -newkey rsa:2048 -nodes -keyout $D/ca.key -out $D/ca.pem -days 365 -subj '/CN=gogrpc test CA' 2>/dev/null
    openssl req -newkey rsa:2048 -nodes -keyout $D/server.key -out $D/server.csr -subj '/CN=grpctest.lan' 2>/dev/null
    printf 'subjectAltName=DNS:grpctest.lan,IP:10.0.3.2\nextendedKeyUsage=serverAuth\n' > $D/ext.cnf
    openssl x509 -req -in $D/server.csr -CA $D/ca.pem -CAkey $D/ca.key -CAcreateserial -out $D/server.pem -days 365 \
      -extfile $D/ext.cnf 2>/dev/null"
  echo "test CA: $D/ca.pem"
fi
# RSA keys: the ROM's ssl.dll has no ECDHE. No ALPN check: the ROM's ssl.dll has no ALPN.
GRPC_ENFORCE_ALPN_ENABLED=false exec nix shell nixpkgs#go -c go run ./server "$D"
