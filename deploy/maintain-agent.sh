#!/usr/bin/env bash
# Only invoked from the server's SSH bundle in a private root-owned directory.
set -euo pipefail
umask 077
[[ $EUID == 0 && ${LOGSCOPE_REMOTE_MAINTENANCE:-} == 1 && -f expected ]] || exit 45
exec 9>/run/logscope-agent-install.lock
flock -n 9 || exit 43
mapfile -t expected <expected
[[ ${#expected[@]} -ge 3 && ${expected[2]} =~ ^[a-f0-9]{64}$ ]] || exit 45
action=${expected[0]}
case "$action" in
  rotate) [[ ${#expected[@]} == 4 && ${expected[3]} =~ ^[a-zA-Z0-9_-]{43}$ ]] || exit 45 ;;
  kube_on|kube_off)
    [[ ${#expected[@]} == 6 && ${expected[3]} =~ ^kube-[1-9][0-9]*$ && ${expected[4]} =~ ^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$ && ${expected[5]} =~ ^[a-f0-9]{64}$ ]] || exit 45
    ;;
  update|repair|remove|docker_on|docker_off|nvidia_on|nvidia_off) [[ ${#expected[@]} == 3 ]] || exit 45 ;;
  *) exit 45 ;;
esac

unit=logscope-agent.service
binary=/usr/local/bin/logscope-agent
service=/etc/systemd/system/$unit
config=/etc/logscope/agent.env
ca=/etc/logscope/agent-ca.pem
drop=$service.d
state=/var/lib/logscope-agent
archive=
queue_conf=$'[Service]\nStateDirectory=logscope-agent\nStateDirectoryMode=0700\nEnvironment=LOGSCOPE_QUEUE_DIR=/var/lib/logscope-agent/queue'
# Never source agent.env or execute the installed program as root.
for path in /etc/logscope /usr/local/bin /etc/systemd/system "$drop"; do
  [[ ! -L $path ]] || exit 46
  if [[ -e $path ]]; then
    [[ -d $path && $(stat -c %u "$path") == 0 && -z $(find "$path" -maxdepth 0 -perm /022 -print) ]] || exit 46
  fi
done
paths=("$binary" "$service" "$ca" "$drop/ca.conf" "$drop/docker.conf" "$drop/nvidia.conf" "$drop/queue.conf" "$config")
for path in "${paths[@]}"; do
  [[ ! -L $path ]] || exit 46
  if [[ -e $path ]]; then
    [[ -f $path && $(stat -c %u "$path") == 0 ]] || exit 46
  fi
done
[[ -f $config && -z $(find "$config" -maxdepth 0 -perm /077 -print) ]] || exit 45
server=$(sed -n 's/^LOGSCOPE_SERVER=//p' "$config")
token=$(sed -n 's/^LOGSCOPE_TOKEN=//p' "$config")
[[ ${server%/} == "${expected[1]}" && $token =~ ^[a-zA-Z0-9_-]{43}$ ]] || exit 45
hash=$(printf %s "$token" | sha256sum)
[[ ${hash%% *} == "${expected[2]}" ]] || exit 45
getent passwd logscope-agent | grep -Eq '^logscope-agent:[^:]*:[1-9][0-9]*:[1-9][0-9]*:[^:]*:/nonexistent:/usr/sbin/nologin$' || exit 46
[[ $(id -gn logscope-agent) == logscope-agent ]] || exit 46
if [[ -f $drop/queue.conf && $(cat "$drop/queue.conf") != "$queue_conf" ]]; then exit 46; fi
if [[ $action == update || $action == repair || $action == remove ]]; then
  [[ ! -L $state ]] || exit 46
  if [[ -e $state ]]; then
    [[ -d $state && $(stat -c %u "$state") == "$(id -u logscope-agent)" && $(stat -c %a "$state") == 700 ]] || exit 46
  fi
fi
if [[ -f $service ]]; then
  grep -Fxq 'User=logscope-agent' "$service" && grep -Fxq "ExecStart=$binary" "$service" || [[ $action == repair ]] || exit 46
fi

active=0
enabled=0
if systemctl is-active --quiet "$unit"; then active=1; fi
if systemctl is-enabled --quiet "$unit"; then enabled=1; fi
if [[ $action != repair && $action != remove ]]; then
  [[ -f $service && -f $binary && $active == 1 ]] || exit 47
fi
if [[ $action == remove ]]; then
  # Do not discard an administrator's additional overrides or other files.
  if [[ -d $drop ]]; then
    [[ -z $(find "$drop" -mindepth 1 -maxdepth 1 ! -name ca.conf ! -name docker.conf ! -name nvidia.conf ! -name queue.conf -print -quit) ]] || exit 46
  fi
elif [[ $action == update || $action == repair ]]; then
  /bin/bash ./verify-agent.sh || exit 58
  if [[ $action == repair && -s ./agent-ca.pem ]]; then
    export SSL_CERT_FILE="$PWD/agent-ca.pem"
  elif [[ -s $ca ]]; then
    export SSL_CERT_FILE="$ca"
  fi
  LOGSCOPE_SERVER="$server" LOGSCOPE_TOKEN="$token" ./logscope-agent -check || exit 42
fi
unset token
if [[ $action == kube_on || $action == kube_off ]]; then
  [[ -x /usr/bin/python3 && -f ./kubernetes-access.py ]] || exit 52
  if [[ $action == kube_on ]]; then
    sum=$(sha256sum "$binary")
    [[ ${sum%% *} == "${expected[5]}" ]] || exit 53
    grep -Fxq 'Environment=LOGSCOPE_QUEUE_DIR=/var/lib/logscope-agent/queue' "$service" || [[ -f $drop/queue.conf ]] || exit 53
  fi
  exec /usr/bin/python3 -I ./kubernetes-access.py "$action" "${expected[3]}" "${expected[4]}"
fi

# A permission change only owns its standard drop-in. Do not overwrite
# a local administrator's additional directives.
case "$action" in
  docker_*)
    if [[ -f $drop/docker.conf ]]; then
      [[ $(cat "$drop/docker.conf") == $'[Service]\nSupplementaryGroups=docker' ]] || exit 46
    fi
    if [[ $action == docker_on ]]; then
      command -v docker >/dev/null && getent group docker >/dev/null && [[ -S /var/run/docker.sock ]] || exit 50
    fi
    paths=("$config" "$drop/docker.conf")
    ;;
  nvidia_*)
    if [[ -f $drop/nvidia.conf ]] && grep -qvE '^(\[Service\]|BindReadOnlyPaths=-/dev/nvidia(ctl|[0-9]+)|DeviceAllow=/dev/nvidia(ctl|[0-9]+) rw)$' "$drop/nvidia.conf"; then exit 46; fi
    if [[ $action == nvidia_on ]]; then
      /bin/bash ./install-agent.sh --print-nvidia-config >nvidia.conf
      [[ -s nvidia.conf ]] || exit 51
    fi
    paths=("$drop/nvidia.conf")
    ;;
  rotate) paths=("$config") ;;
esac

# Copy the old files before stopping anything. Restore all managed paths and
# the previous enable/running state on a failed replacement or removal.
mkdir backup
for i in "${!paths[@]}"; do
  if [[ -e ${paths[i]} ]]; then cp -p -- "${paths[i]}" "backup/$i"; fi
done
had_drop=0
if [[ -d $drop ]]; then had_drop=1; fi
tmp=
replace_file() {
  tmp=$(mktemp "$2.XXXXXXXX")
  install -m "$3" -o root -g root -T "$1" "$tmp"
  mv -fT "$tmp" "$2"
  tmp=
}
finish() {
  local status=$? i
  trap - EXIT
  if [[ -n $tmp && -f $tmp ]]; then unlink "$tmp"; fi
  if (( status != 0 )); then
    trap 'exit 49' ERR
    systemctl stop "$unit" >/dev/null 2>&1 || true
    if (( ! enabled )); then systemctl disable "$unit" >/dev/null 2>&1 || true; fi
    if [[ -n $archive ]]; then
      if [[ -d $archive/state ]]; then mv -T "$archive/state" "$state"; fi
      rmdir "$archive"
    fi
    if (( had_drop )); then install -d -m 0755 "$drop"; fi
    for i in "${!paths[@]}"; do
      if [[ -f backup/$i ]]; then
        cp -p -- "backup/$i" "${paths[i]}"
      elif [[ -f ${paths[i]} ]]; then
        unlink "${paths[i]}"
      fi
    done
    if (( ! had_drop )); then rmdir "$drop" 2>/dev/null || true; fi
    systemctl daemon-reload
    if (( enabled )); then systemctl enable "$unit"; fi
    if (( active )); then systemctl start "$unit"; fi
    status=48
  fi
  for i in "${!paths[@]}"; do
    if [[ -f backup/$i ]]; then unlink "backup/$i"; fi
  done
  rmdir backup
  exit "$status"
}
trap finish EXIT
# Filter by a fixed field name. The new key is never a process argument.
set_field() {
  local field=$1 value=$2 line
  while IFS= read -r line || [[ -n $line ]]; do
    if [[ $line != "$field="* ]]; then printf '%s\n' "$line"; fi
  done <"$config" >next.env
  printf '%s=%s\n' "$field" "$value" >>next.env
  replace_file next.env "$config" 0600
  unlink next.env
}
if [[ $action == remove ]]; then
  if (( active || enabled )) || [[ -f $service ]]; then systemctl disable --now "$unit"; fi
  if systemctl is-active --quiet "$unit"; then exit 48; fi
  for path in "${paths[@]}"; do
    if [[ -f $path ]]; then unlink "$path"; fi
  done
  if (( had_drop )); then rmdir "$drop"; fi
  systemctl daemon-reload
  # Preserve encrypted data under a private root directory, outside the
  # next installation's StateDirectory, before releasing the service UID.
  if [[ -d $state ]]; then
    archive=$(mktemp -d /var/lib/logscope-agent-removed.XXXXXXXX)
    mv -T "$state" "$archive/state"
  fi
  # Keep the shared /etc/logscope directory and any unrelated users or data.
  userdel logscope-agent
else
  if [[ $action == repair ]]; then
    replace_file ./logscope-agent.service "$service" 0644
    if [[ -f $drop/queue.conf ]]; then unlink "$drop/queue.conf"; fi
    if [[ -s ./agent-ca.pem ]]; then replace_file ./agent-ca.pem "$ca" 0600; fi
    if [[ -s $ca ]]; then
      install -d -m 0755 "$drop"
      printf '%s\n' '[Service]' 'LoadCredential=agent-ca.pem:/etc/logscope/agent-ca.pem' \
        'Environment=SSL_CERT_FILE=/run/credentials/%n/agent-ca.pem' >ca.conf
      replace_file ca.conf "$drop/ca.conf" 0644
    fi
    if grep -Fxq 'LOGSCOPE_DOCKER=1' "$config" && [[ ! -f $drop/docker.conf ]]; then
      getent group docker >/dev/null
      install -d -m 0755 "$drop"
      printf '%s\n' '[Service]' 'SupplementaryGroups=docker' >docker.conf
      replace_file docker.conf "$drop/docker.conf" 0644
    fi
    systemctl daemon-reload
    systemctl enable "$unit"
  fi
  case "$action" in
    update|repair)
      # Add write access to one private state directory on pre-19 units.
      if [[ $action == update && ! -f $drop/queue.conf ]] && ! grep -Fxq 'Environment=LOGSCOPE_QUEUE_DIR=/var/lib/logscope-agent/queue' "$service"; then
        install -d -m 0755 "$drop"
        printf '%s\n' "$queue_conf" >queue.conf
        replace_file queue.conf "$drop/queue.conf" 0644
        systemctl daemon-reload
      fi
      replace_file ./logscope-agent "$binary" 0755
      cmp -s ./logscope-agent "$binary" || exit 48
      ;;
    rotate) set_field LOGSCOPE_TOKEN "${expected[3]}" ;;
    docker_on)
      install -d -m 0755 "$drop"
      printf '%s\n' '[Service]' 'SupplementaryGroups=docker' >docker.conf
      replace_file docker.conf "$drop/docker.conf" 0644
      set_field LOGSCOPE_DOCKER 1
      ;;
    docker_off)
      if [[ -f $drop/docker.conf ]]; then unlink "$drop/docker.conf"; fi
      set_field LOGSCOPE_DOCKER 0
      ;;
    nvidia_on)
      install -d -m 0755 "$drop"
      replace_file nvidia.conf "$drop/nvidia.conf" 0644
      ;;
    nvidia_off)
      if [[ -f $drop/nvidia.conf ]]; then unlink "$drop/nvidia.conf"; fi
      ;;
  esac
  case "$action" in docker_*|nvidia_*) systemctl daemon-reload ;; esac
  systemctl restart "$unit"
  # Type=simple may report active before execve. Wait for the actual inode
  # and require the same process to stay alive through a second check.
  for attempt in {1..40}; do
    pid=$(systemctl show "$unit" -p MainPID --value)
    if [[ $pid =~ ^[1-9][0-9]*$ && $binary -ef /proc/$pid/exe ]]; then
      sleep 1
      systemctl is-active --quiet "$unit"
      [[ $binary -ef /proc/$pid/exe && $(systemctl show "$unit" -p MainPID --value) == "$pid" ]] || exit 48
      case "$action" in
        nvidia_on) [[ -c /proc/$pid/root/dev/nvidiactl ]] || exit 48 ;;
        nvidia_off) [[ ! -c /proc/$pid/root/dev/nvidiactl ]] || exit 48 ;;
        docker_on|docker_off)
          gid=$(getent group docker | cut -d: -f3 || true)
          member=0
          if [[ -n $gid ]] && grep -Eq "^Groups:.*[[:space:]]$gid([[:space:]]|$)" "/proc/$pid/status"; then member=1; fi
          if [[ $action == docker_on ]]; then (( member )) || exit 48; else (( ! member )) || exit 48; fi
          ;;
      esac
      exit 0
    fi
    sleep 0.1
  done
  exit 48
fi
