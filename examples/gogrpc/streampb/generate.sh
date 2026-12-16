#!/usr/bin/env bash
# Regenerate stream.pb.go and stream_grpc.pb.go with the protoc-gen-go of the protobuf runtime in use (v1.36.11,
# gosym's runtime/modpatches) and protoc-gen-go-grpc.
set -eu
cd "$(dirname "$0")"
B=$(mktemp -d); trap 'rm -rf "$B"' EXIT
nix shell nixpkgs#go nixpkgs#protobuf -c sh -c "
  set -e
  GOBIN=$B go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.11
  GOBIN=$B go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.5.1
  PATH=$B:\$PATH protoc --go_out=. --go_opt=paths=source_relative \
    --go-grpc_out=. --go-grpc_opt=paths=source_relative stream.proto"
