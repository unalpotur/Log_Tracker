#!/usr/bin/env bash
set -euo pipefail
umask 077
cd -- "$(dirname -- "$0")"
# Preserve PrivateDevices. NVML opens the control node and each adapter
# O_RDWR. Do not expose unrelated devices, modeset or UVM to the agent.
nvidia_config() {
  if [[ ! -c /dev/nvidiactl ]]; then return 0; fi
  if ! command -v nvidia-smi >/dev/null && ! ldconfig -p 2>/dev/null | grep -E '^[[:space:]]*libnvidia-ml\.so\.1 ' >/dev/null; then
    return 0
  fi
  local device
  local nodes=()
  for device in /dev/nvidia[0-9]*; do
    if [[ $device =~ ^/dev/nvidia[0-9]+$ && -c $device && ! -L $device ]]; then nodes+=("$device"); fi
  done
  if (( ${#nodes[@]} )); then
    echo '[Service]'
    for device in /dev/nvidiactl "${nodes[@]}"; do
      printf 'BindReadOnlyPaths=-%s\nDeviceAllow=%s rw\n' "$device" "$device"
    done
  fi
}
if [[ $# == 1 && $1 == --print-nvidia-config ]]; then nvidia_config; exit 0; fi
if (( EUID != 0 )); then echo "Yönetici yetkisi gerekli." >&2; exit 1; fi
if [[ ! -x ./logscope-agent || ! -f ./logscope-agent.service ]]; then echo "Açılmış Linux paketinin içinden çalıştırın." >&2; exit 1; fi
/bin/bash ./verify-agent.sh || exit 58
exec 9>/run/logscope-agent-install.lock
flock -n 9 || { echo "Kurulum devam ediyor." >&2; exit 43; }
if [[ -e /var/lib/logscope-agent || -L /var/lib/logscope-agent || -e /etc/logscope/agent.env || -e /etc/systemd/system/logscope-agent.service || -e /usr/local/bin/logscope-agent || -e /etc/systemd/system/logscope-agent.service.d || -e /etc/logscope/agent-ca.pem ]]; then
  echo "Mevcut kuruluma dokunulmadı. Güncelleme ve anahtar yenileme için README.md dosyasına bakın." >&2; exit 43
fi
if ! getent group systemd-journal >/dev/null; then echo "systemd-journal grubu gerekli." >&2; exit 1; fi
if getent passwd logscope-agent >/dev/null || getent group logscope-agent >/dev/null; then
  echo "logscope-agent hesabı veya grubu zaten var. Mevcut hesaba dokunulmadı." >&2; exit 43
fi
docker=0
nvidia=0
for option in "$@"; do
  case "$option" in
    --docker) docker=1 ;;
    --nvidia) nvidia=1 ;;
    *) echo "Kullanım: sudo ./install-agent.sh [--docker] [--nvidia]" >&2; exit 1 ;;
  esac
done
if (( docker )); then
  if ! command -v docker >/dev/null || ! getent group docker >/dev/null || [[ ! -S /var/run/docker.sock ]]; then
    echo "Docker CLI, docker grubu ve /var/run/docker.sock gerekli." >&2; exit 1
  fi
  echo "Docker grubuna erişim bu makinede root düzeyinde yetki verir."
fi
read -rp "Merkez adresi (https://sunucu:8443): " server
if [[ ! $server =~ ^https://([a-zA-Z0-9.-]+|\[[a-fA-F0-9:]+\])(:[0-9]{1,5})?/?$ && ! $server =~ ^http://127\.0\.0\.1(:[0-9]{1,5})?/?$ ]]; then
  echo "Bir HTTPS adresi veya aynı makine için http://127.0.0.1:8080 girin." >&2; exit 1
fi
read -rsp "Ajan anahtarı: " token
printf '\n'
if [[ ! $token =~ ^[A-Za-z0-9_-]{43}$ ]]; then echo "Geçersiz anahtar biçimi." >&2; exit 1; fi
if [[ ${LOGSCOPE_REMOTE_INSTALL:-0} == 1 ]]; then
  if [[ -s ./agent-ca.pem ]]; then export SSL_CERT_FILE="$PWD/agent-ca.pem"; fi
  LOGSCOPE_SERVER="$server" LOGSCOPE_TOKEN="$token" ./logscope-agent -check || exit 42
fi
install -d -m 0700 /etc/logscope
useradd --system --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin logscope-agent
rollback_new_agent() {
  systemctl disable --now logscope-agent.service >/dev/null 2>&1 || true
  for item in /etc/systemd/system/logscope-agent.service.d/{docker,ca,nvidia}.conf /etc/logscope/{agent.env,agent-ca.pem} /usr/local/bin/logscope-agent /etc/systemd/system/logscope-agent.service; do
    if [[ -f "$item" ]]; then unlink "$item"; fi
  done
  rmdir /etc/systemd/system/logscope-agent.service.d 2>/dev/null || true
  # Never let a recycled UID inherit buffered logs from a failed install.
  if [[ -d /var/lib/logscope-agent && ! -L /var/lib/logscope-agent ]]; then
    local archive
    archive=$(mktemp -d /var/lib/logscope-agent-removed.XXXXXXXX) || return 1
    mv -T /var/lib/logscope-agent "$archive/state" || return 1
  fi
  userdel logscope-agent 2>/dev/null || true
  systemctl daemon-reload
}
trap rollback_new_agent ERR
printf 'LOGSCOPE_SERVER=%s\nLOGSCOPE_TOKEN=%s\nLOGSCOPE_DOCKER=%s\n' "$server" "$token" "$docker" >/etc/logscope/agent.env
unset token
install -m 0755 ./logscope-agent /usr/local/bin/logscope-agent
install -m 0644 ./logscope-agent.service /etc/systemd/system/logscope-agent.service
if [[ ${LOGSCOPE_REMOTE_INSTALL:-0} == 1 && -s ./agent-ca.pem ]]; then
  install -m 0600 ./agent-ca.pem /etc/logscope/agent-ca.pem
  install -d -m 0755 /etc/systemd/system/logscope-agent.service.d
  # systemd 249 supports LoadCredential but ignores the newer %d specifier.
  cat >/etc/systemd/system/logscope-agent.service.d/ca.conf <<'CONF'
[Service]
LoadCredential=agent-ca.pem:/etc/logscope/agent-ca.pem
Environment=SSL_CERT_FILE=/run/credentials/%n/agent-ca.pem
CONF
  chmod 0644 /etc/systemd/system/logscope-agent.service.d/ca.conf
fi
if (( docker )); then
  install -d -m 0755 /etc/systemd/system/logscope-agent.service.d
  printf '[Service]\nSupplementaryGroups=docker\n' > /etc/systemd/system/logscope-agent.service.d/docker.conf
fi
if (( nvidia )); then
  gpu_config=$(nvidia_config)
  if [[ -n $gpu_config ]]; then
    install -d -m 0755 /etc/systemd/system/logscope-agent.service.d
    printf '%s\n' "$gpu_config" >/etc/systemd/system/logscope-agent.service.d/nvidia.conf
  fi
fi
systemctl daemon-reload
if [[ ${LOGSCOPE_REMOTE_INSTALL:-0} == 1 && -s ./agent-ca.pem ]]; then
  # The root preflight uses the temporary CA, the service uses its private copy.
  if ! systemctl show logscope-agent.service -p Environment --value |
       tr ' ' '\n' | grep -Fxq 'SSL_CERT_FILE=/run/credentials/logscope-agent.service/agent-ca.pem'; then
    echo "systemd ajanın CA sertifikası yolunu yükleyemedi." >&2
    trap - ERR
    rollback_new_agent
    exit 44
  fi
fi
systemctl enable --now logscope-agent.service
systemctl is-active logscope-agent.service
trap - ERR
echo "Ajan çalışıyor. Bağlantıyı panelde Ajanlar ekranından kontrol edin."
