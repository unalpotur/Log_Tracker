#!/usr/bin/env bash
# Called before executing the incoming binary, from the unpacked package.
set -euo pipefail
reject() {
  echo "Ajan imzası doğrulanamadı. Güvenilen açık anahtarı, paketi ve OpenSSL sürümünü kontrol edin." >&2
  exit 58
}
trusted() {
  [[ ! -L $1 && $(stat -c %u -- "$1") == "$EUID" ]] || return 1
  local mode
  mode=$(stat -c %a -- "$1") || return 1
  (( (8#$mode & 022) == 0 ))
}
# Explicit key paths are for offline checks. The installers always use the
# root-managed local path, never a key carried by the incoming package.
case $# in
  0)
    key=/etc/logscope/agent-signing.pub
    if [[ -e /etc/logscope || -L /etc/logscope ]]; then
      [[ -d /etc/logscope && -x /etc/logscope ]] && trusted /etc/logscope || reject
    fi
    if [[ ! -e $key && ! -L $key ]]; then exit 0; fi
    ;;
  1) key=$1 ;;
  *) reject ;;
esac
[[ -f $key ]] && trusted "$key" || reject
[[ -f ./logscope-agent && ! -L ./logscope-agent && -f ./logscope-agent.sig && ! -L ./logscope-agent.sig ]] || reject
[[ $(stat -c %s ./logscope-agent.sig) == 64 ]] || reject
openssl pkey -pubin -in "$key" -noout -text_pub 2>/dev/null | grep -Fx 'ED25519 Public-Key:' >/dev/null || reject
openssl pkeyutl -verify -rawin -pubin -inkey "$key" -sigfile ./logscope-agent.sig -in ./logscope-agent >/dev/null 2>&1 || reject
