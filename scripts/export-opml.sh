#!/usr/bin/env bash
# Копия списка фидов Miniflux в OPML раз в неделю (homelab-export-opml.timer): $BACKUP_ROOT/miniflux/feeds-<дата>.opml.
# Фиды есть и в дампе базы, но OPML открывает любая читалка без восстановления PostgreSQL.
# Без MINIFLUX_API_KEY - одно напоминание и тишина: это не сбой копии.
set -euo pipefail
# shellcheck source=SCRIPTDIR/lib.sh
source "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/lib.sh"

BACKUP_ROOT=$(env_get BACKUP_ROOT "$HOMELAB_ENV"); BACKUP_ROOT=${BACKUP_ROOT:-/mnt/backup}
KEEP_DAYS=$(env_get BACKUP_KEEP_DAYS "$HOMELAB_ENV"); KEEP_DAYS=${KEEP_DAYS:-30}
# Копия рядом с базой не спасает от потери диска: без смонтированного тома копий не делаем, как backup.sh.
REQUIRE_MOUNT=$(env_get BACKUP_REQUIRE_MOUNT "$HOMELAB_ENV"); REQUIRE_MOUNT=${REQUIRE_MOUNT:-yes}

# export_fail REASON - сбой копии: алерт как у backup.sh и код 1.
export_fail() {
  log "ошибка: $1" >&2
  notify "🧊 OPML Miniflux не сохранён: $1
👉 Подробности: journalctl -u homelab-export-opml -n 50" backup-fail
  return 1
}

run_export() {
  local dest="$BACKUP_ROOT/miniflux" out tmp rc=0
  # В списке фидов личные подписки: копия доступна только root.
  umask 077
  if [[ "$REQUIRE_MOUNT" == "yes" ]] && ! mountpoint -q "$BACKUP_ROOT"; then
    export_fail "диск копий $BACKUP_ROOT не подключён, проверь: mountpoint $BACKUP_ROOT, потом sudo mount -a"
    return 1
  fi
  mkdir -p "$dest"
  out="$dest/feeds-$(date +%Y-%m-%d).opml"
  # Сначала во временный файл: оборванный ответ не должен заменить копию прошлой недели.
  tmp=$(mktemp "$dest/.feeds.XXXXXX")
  miniflux_get /v1/export >"$tmp" || rc=$?
  if [[ $rc -eq 2 ]]; then
    rm -f "$tmp"
    return 0
  fi
  if [[ $rc -eq 3 ]]; then
    rm -f "$tmp"
    export_fail "Miniflux отклонил MINIFLUX_API_KEY - ключ неверный или отозван. Создай новый ключ в Miniflux (API Keys) и сохрани в Сейфе панели"
    return 1
  fi
  if [[ $rc -ne 0 ]]; then
    rm -f "$tmp"
    export_fail "Miniflux не ответил на /v1/export"
    return 1
  fi
  # Отозванный ключ даёт 401 выше, а здесь ловится чужая страница: адрес ведёт не на Miniflux.
  if ! grep -q '<opml' "$tmp"; then
    rm -f "$tmp"
    export_fail "ответ /v1/export не похож на OPML"
    return 1
  fi
  mv "$tmp" "$out"
  log "OPML Miniflux: копия $out"
  # Только файлы с нашими именами: OPML, положенный в каталог руками, не трогается.
  find "$dest" -maxdepth 1 -name 'feeds-20??-??-??.opml' -mtime "+$KEEP_DAYS" -delete
}

main() {
  [[ $EUID -eq 0 ]] || die "нужен root"
  run_export
}

# Тесты подключают файл через source ради отдельных функций: main только при прямом запуске.
[[ "${BASH_SOURCE[0]}" != "$0" ]] || main "$@"
