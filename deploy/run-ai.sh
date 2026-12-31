#!/usr/bin/env bash
# Private Logscope model manager. The panel can only choose local GGUF files.
set -euo pipefail
umask 077
ulimit -c 0
if [[ $# != 2 || ! -f $1 || ! -r $1 || $2 != /*.sock ]]; then
  echo "Kullanım: ./run-ai.sh MODEL.gguf /özel/dizin/logscope.sock" >&2
  exit 1
fi
socket=$2
dir=$(dirname -- "$socket")
here=$(cd -- "$(dirname -- "$0")" && pwd)
manager=${LOGSCOPE_AI_BIN:-$here/logscope-ai}
if [[ ! -v LOGSCOPE_AI_BIN && ! -x $manager ]]; then
  manager="$here/../bin/logscope-ai"
fi
if [[ ! -x $manager ]]; then
  echo "logscope-ai bulunamadı. Güncel paketi açın veya scripts/build.sh çalıştırın." >&2
  exit 1
fi
if [[ -L $1 ]]; then echo "Model normal bir GGUF dosyası olmalı." >&2; exit 1; fi
if [[ ! -d $dir || -L $dir || ! -O $dir || $(stat -c '%a' -- "$dir") != 700 ]]; then
  echo "Soket için bu kullanıcıya ait, izinleri 0700 olan bir dizin seçin." >&2
  exit 1
fi
if [[ -e $socket && ! -S $socket || -L $socket || -L $socket.lock || $socket == *,* || $(printf %s "$socket" | wc -c) -gt 107 ]]; then
  echo "Geçersiz soket yolu." >&2
  exit 1
fi
# Keep the lock across exec. llama-server can leave the socket behind even
# after a clean shutdown. Only remove an owned socket that refuses connection.
exec 9>>"$socket.lock"
if ! flock -n 9; then
  echo "Bu sokette çalışan bir sunucu var." >&2
  exit 1
fi
if [[ -S $socket ]]; then
  python3 -I -B - "$socket" <<'PY'
import os, socket, stat, sys
path = sys.argv[1]
before = os.lstat(path)
if not stat.S_ISSOCK(before.st_mode) or before.st_uid != os.geteuid():
    sys.exit("Soket bu kullanıcıya ait değil.")
with socket.socket(socket.AF_UNIX) as probe:
    probe.settimeout(1)
    try:
        probe.connect(path)
    except ConnectionRefusedError:
        if not os.path.samestat(before, os.lstat(path)):
            sys.exit("Soket değişti.")
        os.unlink(path)
    else:
        sys.exit("Bu sokette çalışan bir sunucu var.")
PY
fi
exec "$manager" -model "$(realpath -- "$1")" -socket "$socket" -state "${LOGSCOPE_AI_STATE:-$dir}"
