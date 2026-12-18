#!/usr/bin/env bash
# Regenerates Go protobuf and gRPC stubs under internal/api/bosunv1 from
# proto/bosun/v1/*.proto.
set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
proto_root="$repo_root/proto"
out_dir="$repo_root/internal/api/bosunv1"

for tool in protoc protoc-gen-go protoc-gen-go-grpc; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "error: required tool '$tool' not found on PATH" >&2
    exit 1
  fi
done

mkdir -p "$out_dir"
rm -f "$out_dir"/*.pb.go

protoc \
  -I "$proto_root" \
  --go_out="$out_dir" \
  --go_opt=paths=source_relative \
  --go-grpc_out="$out_dir" \
  --go-grpc_opt=paths=source_relative \
  "$proto_root"/bosun/v1/*.proto

# Flatten source_relative subdirectory (bosun/v1/*.pb.go -> *.pb.go).
mv "$out_dir"/bosun/v1/*.pb.go "$out_dir/"
rmdir "$out_dir/bosun/v1" "$out_dir/bosun"
