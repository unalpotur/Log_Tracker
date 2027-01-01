#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "$0")/.."
key=${LOGSCOPE_AGENT_SIGNING_KEY:-}
unset LOGSCOPE_AGENT_SIGNING_KEY
if [[ -n $key ]]; then
  [[ $key == /* && -f $key && ! -L $key && $(stat -c %u -- "$key") == "$EUID" ]] &&
    (( (8#$(stat -c %a -- "$key") & 077) == 0 )) &&
    openssl pkey -in "$key" -noout -text_pub -passin pass: | grep -Fx 'ED25519 Public-Key:' >/dev/null ||
    { echo "İmzalama için yalnızca sahibine açık Ed25519 anahtarının tam yolunu verin." >&2; exit 1; }
  case "$(realpath -- "$key")" in "$PWD"/*) echo "Özel anahtarı proje dışında tutun." >&2; exit 1 ;; esac
fi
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
# A subsequent unsigned build must never embed a previous signature.
for sig in deploy/assets/agent-{amd64,arm64}.sig "$out/logscope-agent.sig"; do
  if [[ -e $sig || -L $sig ]]; then unlink "$sig"; fi
done
for arch in amd64 arm64; do
  asset=deploy/assets/agent-$arch
  GOARCH="$arch" go build -buildvcs=false -trimpath -ldflags="-s -w" -o "$asset" ./cmd/agent
  if [[ -n $key ]]; then
    openssl pkeyutl -sign -rawin -inkey "$key" -in "$asset" -out "$asset.sig"
    test "$(stat -c %s "$asset.sig")" = 64
    openssl pkeyutl -verify -rawin -inkey "$key" -in "$asset" -sigfile "$asset.sig" >/dev/null
  fi
done
install -m 0755 "deploy/assets/agent-$GOARCH" "$out/logscope-agent"
if [[ -n $key ]]; then install -m 0644 "deploy/assets/agent-$GOARCH.sig" "$out/logscope-agent.sig"; fi
go build -trimpath -ldflags="-s -w" -o "$out/logscope-ai" ./cmd/ai
go build -trimpath -ldflags="-s -w" -o "$out/logscope-server" ./cmd/server
