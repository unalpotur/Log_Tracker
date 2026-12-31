#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "$0")/.."
export CGO_ENABLED=0 GOOS=linux GOARCH="${1:-$(go env GOARCH)}"
case "$GOARCH" in amd64|arm64) ;; *) echo "Desteklenen mimariler amd64 ve arm64" >&2; exit 1;; esac
if [[ ${UI_BUILT:-0} != 1 ]]; then
  npm --prefix web ci --no-fund --no-audit
  npm --prefix web run build
fi
test -s web/dist/index.html
out=${OUTPUT_DIR:-bin}
mkdir -p "$out"
mkdir -p deploy/assets
for arch in amd64 arm64; do
  GOARCH="$arch" go build -buildvcs=false -trimpath -ldflags="-s -w" -o "deploy/assets/agent-$arch" ./cmd/agent
done
install -m 0755 "deploy/assets/agent-$GOARCH" "$out/logscope-agent"
go build -trimpath -ldflags="-s -w" -o "$out/logscope-ai" ./cmd/ai
go build -trimpath -ldflags="-s -w" -o "$out/logscope-server" ./cmd/server
