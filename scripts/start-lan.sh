#!/usr/bin/env bash
# Start a persistent development database using an existing local mkcert CA.
set -euo pipefail
cd -- "$(dirname -- "$0")/.."
umask 077
ip=${1:-}
port=${2:-18443}
if [[ ! $ip =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ || ! $port =~ ^[1-9][0-9]{0,4}$ ]] || (( port > 65535 )); then
  echo "Kullanım: ./scripts/start-lan.sh SUNUCU_IPV4 [PORT]" >&2
  exit 1
fi
if ! ip -o -4 addr show scope global | awk '{split($4,parts,"/"); print parts[1]}' | grep -Fxq "$ip"; then
  echo "Bu makinenin yerel ağ IP adresini girin." >&2
  exit 1
fi
if [[ ! -x bin/logscope-server ]]; then echo "Önce ./scripts/build.sh çalıştırın." >&2; exit 1; fi
ca="$(mkcert -CAROOT)/rootCA.pem"
if [[ ! -s $ca ]]; then echo "Bu kullanım için önceden yapılandırılmış bir mkcert CA gerekli." >&2; exit 1; fi
mkdir -p .runtime
chmod 700 .runtime
cert=".runtime/$ip.pem"
key=".runtime/$ip.key"
if [[ ! -s $cert || ! -s $key ]] || ! openssl verify -CAfile "$ca" -verify_ip "$ip" "$cert" >/dev/null; then
  mkcert -key-file "$key" -cert-file "$cert" "$ip" localhost 127.0.0.1
fi
if [[ ! -f .runtime/admin-password ]]; then
  (set -C; openssl rand -hex 20 >.runtime/admin-password)
fi
chmod 600 .runtime/admin-password "$key"
# Only the local launcher knows the dedicated private model socket.
if [[ ! -v LOGSCOPE_AI_SOCKET && -S "$PWD/.runtime/analysis/logscope.sock" ]]; then
  export LOGSCOPE_AI_SOCKET="$PWD/.runtime/analysis/logscope.sock"
fi
export LOGSCOPE_PASSWORD
LOGSCOPE_PASSWORD=$(cat .runtime/admin-password)
echo "Panel https://$ip:$port/#install"
echo "Yönetici parolası $PWD/.runtime/admin-password dosyasında."
exec ./bin/logscope-server -addr "0.0.0.0:$port" -db .runtime/logscope.db \
  -tls-cert "$cert" -tls-key "$key" -public-url "https://$ip:$port" -agent-ca "$ca"
