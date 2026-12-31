#!/usr/bin/env bash
set -euo pipefail
umask 077
if (( EUID != 0 || $# != 2 )); then
  echo "Kullanım: sudo ./renew-tls.sh fullchain.pem privkey.pem" >&2
  exit 1
fi
cert=$(realpath -- "$1")
key=$(realpath -- "$2")
dir=/etc/logscope-tls
group=logscope-tls
openssl x509 -in "$cert" -noout -checkend 0 >/dev/null
openssl pkey -in "$key" -passin pass: -noout -check >/dev/null
if ! cmp -s <(openssl x509 -in "$cert" -noout -pubkey) <(openssl pkey -in "$key" -passin pass: -pubout); then
  echo 'Sertifika ve özel anahtar eşleşmiyor.' >&2
  exit 1
fi
if [[ -L $dir ]]; then echo "Sertifika dizini bir bağlantı olamaz." >&2; exit 1; fi
if ! getent group "$group" >/dev/null; then
  groupadd --system "$group"
fi
gid=$(getent group "$group" | cut -d: -f3)
if [[ -n $(getent group "$group" | cut -d: -f4) ]] || getent passwd | awk -F: -v gid="$gid" '$4 == gid { found=1 } END { exit !found }'; then
  echo "logscope-tls yalnızca servis için ayrılmış bir grup olmalı." >&2
  exit 1
fi
install -d -o root -g "$group" -m 0750 "$dir"
tmp=$(mktemp -d "$dir/.new.XXXXXXXX")
cleanup_tls() {
  find "$tmp" -type f -delete
  rmdir "$tmp"
}
trap cleanup_tls EXIT
install -o root -g "$group" -m 0640 "$cert" "$tmp/chain.pem"
install -o root -g "$group" -m 0640 "$key" "$tmp/key.pem"
mv -fT "$tmp/key.pem" "$dir/key.pem"
mv -fT "$tmp/chain.pem" "$dir/chain.pem"
echo "TLS dosyaları güncellendi."
