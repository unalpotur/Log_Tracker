#!/usr/bin/env bash
set -euo pipefail
umask 077
if (( EUID != 0 )); then echo "Yönetici yetkisi gerekli." >&2; exit 1; fi
if [[ -e /etc/logscope/server.env || -e /etc/systemd/system/logscope-server.service || -e /usr/local/bin/logscope-server ]]; then
  echo "Mevcut kuruluma dokunulmadı. Güncelleme için README.md dosyasına bakın." >&2; exit 1
fi
tls=0
ca=
if [[ ${1:-} == --tls && ( $# == 3 || ( $# == 5 && $4 == --agent-ca ) ) ]]; then
  cert=$(realpath "$2")
  key=$(realpath "$3")
  if [[ ! -s $cert || ! -s $key ]]; then echo "Sertifika veya anahtar bulunamadı." >&2; exit 1; fi
  if (( $# == 5 )); then
    ca=$(realpath "$5")
    if [[ ! -s $ca ]] || grep -q 'PRIVATE KEY' "$ca" || ! openssl x509 -in "$ca" -noout -ext basicConstraints | grep -q 'CA:TRUE'; then
      echo "Ajana iletilecek açık CA sertifikası geçersiz." >&2; exit 1
    fi
  fi
  tls=1
elif (( $# != 0 )); then echo "Kullanım: sudo ./install-server.sh [--tls fullchain.pem privkey.pem [--agent-ca rootCA.pem]]" >&2; exit 1; fi
cd -- "$(dirname -- "$0")"
if [[ ! -x ./logscope-server || ! -f ./logscope-server.service ]]; then echo "Açılmış Linux paketinin içinden çalıştırın." >&2; exit 1; fi
if (( tls )); then
  read -rp "Ajanların erişeceği merkez adresi (ör. https://logs.example.com:8443): " public
  if [[ ! $public =~ ^https://([a-zA-Z0-9.-]+|\[[a-fA-F0-9:]+\])(:([0-9]{1,5}))?/?$ ]]; then
    echo "Merkezin HTTPS adresini girin." >&2; exit 1
  fi
  host=${BASH_REMATCH[1],,}
  port=${BASH_REMATCH[3]:-443}
  if [[ $host == localhost || $host == 127.* || $host == 0.0.0.0 || $host == '[::]' || $host == '[::1]' ]] || (( 10#$port < 1 || 10#$port > 65535 )); then
    echo "Ajanların ulaşabileceği bir IP veya DNS adı ve geçerli port girin." >&2; exit 1
  fi
fi
read -rsp "Yeni yönetici parolası (en az 12 karakter): " password
printf '\n'
if (( ${#password} < 12 )) || [[ $password == *"'"* ]]; then echo "En az 12 karakter kullanın. Tek tırnak kabul edilmiyor." >&2; exit 1; fi
read -rsp "Parolayı tekrarlayın: " confirm
printf '\n'
if [[ $password != "$confirm" ]]; then echo "Parolalar eşleşmiyor." >&2; exit 1; fi
install -d -m 0700 /etc/logscope
printf "LOGSCOPE_PASSWORD='%s'\n" "$password" > /etc/logscope/server.env
unset password confirm
install -m 0755 ./logscope-server /usr/local/bin/logscope-server
install -m 0644 ./logscope-server.service /etc/systemd/system/logscope-server.service
if (( tls )); then
  printf 'LOGSCOPE_PUBLIC_URL=%s\n' "$public" >> /etc/logscope/server.env
  install -m 0600 "$cert" /etc/logscope/chain.pem
  install -m 0600 "$key" /etc/logscope/key.pem
  install -d -m 0755 /etc/systemd/system/logscope-server.service.d
  cat >/etc/systemd/system/logscope-server.service.d/tls.conf <<'CONF'
[Service]
LoadCredential=chain.pem:/etc/logscope/chain.pem
LoadCredential=key.pem:/etc/logscope/key.pem
ExecStart=
ExecStart=/usr/local/bin/logscope-server -db /var/lib/logscope/logscope.db -addr 0.0.0.0:8443 -tls-cert /run/credentials/%n/chain.pem -tls-key /run/credentials/%n/key.pem
CONF
  if [[ -n $ca ]]; then
    install -m 0600 "$ca" /etc/logscope/server-agent-ca.pem
    cat >>/etc/systemd/system/logscope-server.service.d/tls.conf <<'CONF'
LoadCredential=agent-ca.pem:/etc/logscope/server-agent-ca.pem
Environment=LOGSCOPE_AGENT_CA=/run/credentials/%n/agent-ca.pem
CONF
  fi
fi
systemctl daemon-reload
systemctl enable --now logscope-server.service
systemctl is-active logscope-server.service
if (( tls )); then echo "Panel HTTPS üzerinden 8443 portunda."; else echo "Yerel panel http://127.0.0.1:8080"; fi
