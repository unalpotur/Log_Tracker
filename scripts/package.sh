#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "$0")/.."
key=${LOGSCOPE_AGENT_SIGNING_KEY:-}
unset LOGSCOPE_AGENT_SIGNING_KEY
mkdir -p release
temp=$(mktemp -d -t logscope-build.XXXXXXXX)
cleanup_build() {
  find "$temp" -type f -delete
  find "$temp" -depth -type d -empty -delete
}
trap cleanup_build EXIT
npm --prefix web ci --no-fund --no-audit
npm --prefix web run build
export UI_BUILT=1
for arch in amd64 arm64; do
  name=logscope-linux-$arch
  folder=$temp/$name
  LOGSCOPE_AGENT_SIGNING_KEY="$key" OUTPUT_DIR=$folder ./scripts/build.sh "$arch"
  # The first build embeds both agents, including on a clean checkout.
  if [[ $arch == amd64 ]]; then
    test -s deploy/assets/agent-amd64 && test -s deploy/assets/agent-arm64 || exit 1
    go test ./...
    go vet ./...
  fi
  cp deploy/{*.service,*.timer,*.sh,kubernetes-access.py,logscope_watch.py} README.md PLAN.md DESIGN.md LICENSE "$folder"
  cp -R docs "$folder/"
  mkdir -p "$folder/licenses"
  for lib in react react-dom scheduler lucide-react @fontsource-variable/public-sans; do
    cp "web/node_modules/$lib/LICENSE" "$folder/licenses/${lib##*/}.txt"
  done
  go_license="$(go env GOROOT)/LICENSE"
  if [[ ! -r "$go_license" ]]; then
    series=$(go env GOVERSION | sed -E 's/^go([0-9]+\.[0-9]+).*/\1/')
    go_license="/usr/share/doc/golang-$series-go/copyright"
  fi
  cp "$go_license" "$folder/licenses/go.txt"
  go list -m -f '{{if not .Main}}{{.Dir}}{{end}}' all | while read -r src; do
    if [[ -f $src/LICENSE ]]; then cp "$src/LICENSE" "$folder/licenses/${src##*/}.txt"; fi
  done
  tar -C "$temp" -czf "release/$name.tar.gz" "$name"
  (cd release && sha256sum "$name.tar.gz" > "$name.tar.gz.sha256" && sha256sum -c "$name.tar.gz.sha256")
done
