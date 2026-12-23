#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
OUT="${1:-$ROOT/site/public/wasm-c2w}"

echo "==> Cross-compiling scry and scry-demo for linux/riscv64"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

(cd "$ROOT" && CGO_ENABLED=0 GOOS=linux GOARCH=riscv64 go build -ldflags="-s -w" -o "$TMP/scry" .)
(cd "$ROOT" && CGO_ENABLED=0 GOOS=linux GOARCH=riscv64 go build -ldflags="-s -w" -o "$TMP/scry-demo" ./hack/wasm-demo)

cat <<'EOF' > "$TMP/Dockerfile"
FROM --platform=linux/riscv64 alpine:3.21
COPY scry /usr/local/bin/scry
COPY scry-demo /usr/local/bin/scry-demo
ENV TERM=xterm-256color
ENTRYPOINT ["/usr/local/bin/scry-demo"]
EOF

echo "==> Building scry-wasm-demo:latest (linux/riscv64)"
docker build --platform linux/riscv64 -t scry-wasm-demo:latest "$TMP"

echo "==> Converting container to browser WASM via c2w --to-js -> $OUT/"
mkdir -p "$OUT"
c2w --to-js --target-arch=riscv64 scry-wasm-demo:latest "$OUT/"
ls -lh "$OUT/"
