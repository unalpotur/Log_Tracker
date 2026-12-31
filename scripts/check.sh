#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "$0")/.."

if (( $# > 1 )) || [[ $# == 1 && $1 != --install-chromium ]]; then
  echo 'Usage: ./scripts/check.sh [--install-chromium]' >&2
  exit 2
fi

export GOMAXPROCS="${GOMAXPROCS:-4}"
export GOTOOLCHAIN="$(go env GOVERSION)"
tools=$(mktemp -d -t logscope-check.XXXXXXXX)
cleanup_check_tools() {
  find "$tools" -type f -delete
  find "$tools" -depth -type d -empty -delete
}
trap cleanup_check_tools EXIT

echo 'Checking Go, Python and shell sources'
go mod verify
GOBIN="$tools" go install honnef.co/go/tools/cmd/staticcheck@v0.8.2
GOBIN="$tools" go install golang.org/x/vuln/cmd/govulncheck@v1.11.0
for script in deploy/*.sh scripts/*.sh; do bash -n "$script"; done
python3 -IB scripts/check-docs.py
python3 -IB -m unittest discover -s deploy -p 'test_*.py'

echo 'Building the panel, server and Linux agents'
npm --prefix web ci --no-audit --no-fund
(
  cd web
  ./node_modules/.bin/prettier --check src tests index.html playwright.config.ts vite.config.js
)
npm --prefix web run build
UI_BUILT=1 ./scripts/build.sh

echo 'Checking Go concurrency, static analysis and dependencies'
go vet ./...
"$tools/staticcheck" ./...
"$tools/govulncheck" ./...
go test -count=1 -race -cover -timeout 8m ./...

echo 'Testing HTTPS and web workflows on disposable centers'
CHECK_TLS_ROTATION=1 python3 -IB scripts/check-tls.py
if [[ ${1:-} == --install-chromium ]]; then
  (cd web && ./node_modules/.bin/playwright install --with-deps chromium)
  export PLAYWRIGHT_CHANNEL=chromium
fi
npm --prefix web test
