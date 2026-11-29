#!/usr/bin/env bash
# Копия баз сервиса: все SQLite *.db из /srv/<svc>/data или дамп pg_dump, если там каталог PostgreSQL.
#   backup.sh <svc> [метка]   — один сервис; метка попадает в имя файла (pre-update, manual)
#   backup.sh --all           — все сервисы, у которых есть базы, и секреты; так запускает homelab-backup.timer
#   backup.sh secrets         — только секреты: tar каталога /srv/secrets, зашифрованный age ключом AGE_RECIPIENT
# После каждого запуска пишется /var/lib/homelab/backups.json — список копий для панели (сами копии ей не видны).
# Копия SQLite снимается через sqlite3 .backup: простое копирование файла в режиме WAL даёт битый снимок.
set -euo pipefail
# shellcheck source=SCRIPTDIR/lib.sh
source "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/lib.sh"

BACKUP_ROOT=$(env_get BACKUP_ROOT "$HOMELAB_ENV"); BACKUP_ROOT=${BACKUP_ROOT:-/mnt/backup}
KEEP_DAYS=$(env_get BACKUP_KEEP_DAYS "$HOMELAB_ENV"); KEEP_DAYS=${KEEP_DAYS:-30}
# Копия рядом с базой не спасает от потери диска, поэтому по умолчанию без смонтированного тома копий не делаем.
REQUIRE_MOUNT=$(env_get BACKUP_REQUIRE_MOUNT "$HOMELAB_ENV"); REQUIRE_MOUNT=${REQUIRE_MOUNT:-yes}

# В базах личные данные: копии доступны только root.
umask 077

backup_db() {
  local svc=$1 db=$2 tag=$3 dest name out owner tmp check
  dest="$BACKUP_ROOT/$svc"
  name=$(basename "$db" .db)
  out="$dest/$name-$(date +%Y-%m-%d)${tag:+-$tag-$(date +%H%M%S)}.db"
  mkdir -p "$dest"

  # sqlite3 запускается от владельца базы: если root создаст файлы -wal и -shm, служба потом не откроет базу.
  owner=$(stat -c '%u:%g' "$db")
  tmp=$(mktemp -d)
  chown "$owner" "$tmp"
  setpriv --reuid="${owner%:*}" --regid="${owner#*:}" --clear-groups \
    sqlite3 -init /dev/null "$db" ".backup '$tmp/copy.db'" || { rm -rf "$tmp"; die "$svc: sqlite3 .backup для $name не сработал"; }

  check=$(sqlite3 -init /dev/null "$tmp/copy.db" 'PRAGMA quick_check;')
  if [[ "$check" != "ok" ]]; then
    rm -rf "$tmp"
    die "$svc: копия $name не прошла проверку: $check"
  fi
  mv "$tmp/copy.db" "$out"
  rm -rf "$tmp"
  gzip -f "$out"
  log "$svc: копия $out.gz"
}

# backup_pg SVC TAG - дамп PostgreSQL из контейнера SVC. Файлы кластера на ходу копировать нельзя: снимок
# выйдет несогласованным. Дамп сначала пишется во временный файл, чтобы оборванный не занял место настоящего.
backup_pg() {
  local svc=$1 tag=$2 dest out tmp
  dest="$BACKUP_ROOT/$svc"
  out="$dest/$svc-$(date +%Y-%m-%d)${tag:+-$tag-$(date +%H%M%S)}.sql.gz"
  mkdir -p "$dest"
  tmp=$(mktemp "$dest/.$svc.XXXXXX")
  # Подоболочка со своей ловушкой EXIT: временный файл удаляется и при die, и при остановке юнита во время дампа
  # (systemd шлёт SIGTERM всем процессам юнита). Ловушка на весь скрипт заменила бы ловушки вызывающего.
  (
    trap 'rm -f "$tmp"' EXIT
    # shellcheck disable=SC2016 # переменные раскрывает sh внутри контейнера, из его окружения
    if ! docker exec "$svc" sh -c 'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB"' | gzip >"$tmp"; then
      die "$svc: pg_dump не сработал (контейнер запущен?)"
    fi
    # pg_dump пишет эту строку в самом конце: без неё дамп оборван. grep -c читает вход до конца, а grep -q
    # закрыл бы канал раньше, и pipefail принял бы SIGPIPE у gzip за сбой.
    if ! gzip -t "$tmp" || ! gzip -dc "$tmp" | grep -c 'PostgreSQL database dump complete' >/dev/null; then
      die "$svc: дамп pg_dump не прошёл проверку"
    fi
    mv "$tmp" "$out"
  ) || exit 1
  log "$svc: копия $out"
}

backup_service() {
  local svc=$1 tag=${2:-} data="$SRV_DIR/$1/data" found=0 db
  [[ -d "$data" ]] || die "$svc: нет каталога $data"
  if is_postgres "$svc"; then
    backup_pg "$svc" "$tag"
    found=1
  fi
  while IFS= read -r -d '' db; do
    backup_db "$svc" "$db" "$tag"
    found=1
  done < <(find "$data" -maxdepth 1 -name '*.db' -print0)
  [[ $found -eq 1 ]] || log "$svc: баз в $data нет, копировать нечего"
}

# prune_service SVC — удалить старые копии. Только файлы с именами наших баз: в каталоге могут лежать копии,
# которые сервис делает сам, а /mnt/backup/legacy не трогается вовсе.
prune_service() {
  local svc=$1 db name
  if is_postgres "$svc"; then
    find "$BACKUP_ROOT/$svc" -maxdepth 1 -name "$svc-20??-??-??*.sql.gz" -mtime "+$KEEP_DAYS" -delete
  fi
  while IFS= read -r -d '' db; do
    name=$(basename "$db" .db)
    find "$BACKUP_ROOT/$svc" -maxdepth 1 -name "$name-20??-??-??*.db.gz" -mtime "+$KEEP_DAYS" -delete
  done < <(find "$SRV_DIR/$svc/data" -maxdepth 1 -name '*.db' -print0)
}

# backup_secrets — копия секретов, зашифрованная открытым ключом. Расшифровать можно только закрытым ключом,
# которого на сервере нет: копия на сетевом томе не выдаёт секреты.
backup_secrets() {
  local recipient dest out
  recipient=$(env_get AGE_RECIPIENT "$HOMELAB_ENV")
  if [[ -z "$recipient" ]]; then
    log "AGE_RECIPIENT не задан: копия секретов не сделана"
    return 0
  fi
  command -v age >/dev/null || die "нет age: копия секретов не сделана (apt install age)"
  dest="$BACKUP_ROOT/secrets"
  out="$dest/secrets-$(date +%Y-%m-%d).tar.age"
  mkdir -p "$dest"
  if ! tar -C "$(dirname "$SECRETS_DIR")" -czf - "$(basename "$SECRETS_DIR")" | age -r "$recipient" -o "$out.tmp"; then
    rm -f "$out.tmp"
    die "копия секретов не сделана: tar или age завершились с ошибкой"
  fi
  mv "$out.tmp" "$out"
  find "$dest" -maxdepth 1 -name 'secrets-20??-??-??.tar.age' -mtime "+$KEEP_DAYS" -delete
  log "секреты: копия $out"
}

# write_summary — список копий для экрана «Морозильник»: сервис, файл, размер, время.
write_summary() {
  local out="$STATE_DIR/backups.json"
  [[ -d "$BACKUP_ROOT" ]] || return 0
  mkdir -p "$STATE_DIR"
  if ! find "$BACKUP_ROOT" -mindepth 2 -maxdepth 2 -not -path "$BACKUP_ROOT/legacy/*" \
    \( -name '*.db.gz' -o -name '*.sql.gz' -o -name '*.tar.age' \) -printf '%P\t%s\t%T@\n' |
    jq -R -s -c '[split("\n")[] | select(. != "") | split("\t") |
      {svc: (.[0] | split("/")[0]), file: (.[0] | split("/")[1]), size: (.[1] | tonumber), ts: (.[2] | tonumber | floor)}]
      | sort_by(-.ts)' >"$out.tmp"; then
    rm -f "$out.tmp"
    log "сводка копий не записана"
    return 0
  fi
  chmod 0644 "$out.tmp"
  mv "$out.tmp" "$out"
}

# backup_all - копии всех сервисов с базами и секретов, сводка и одно уведомление о сбоях. Код 1, если хоть
# одна копия не сделана.
backup_all() {
  local failed=() dir svc
  for dir in "$SRV_DIR"/*/data; do
    svc=$(basename "$(dirname "$dir")")
    has_db "$svc" || continue
    # Сбой одного сервиса не должен оставить без копии остальные.
    if ( backup_service "$svc" ); then
      prune_service "$svc"
    else
      failed+=("$svc")
    fi
  done
  ( backup_secrets ) || failed+=(секреты)
  write_summary
  if [[ ${#failed[@]} -gt 0 ]]; then
    notify "🧊 Бэкап с ошибками: не сделаны копии — ${failed[*]}
👉 Подробности: journalctl -u homelab-backup -n 50" backup-fail
    return 1
  fi
}

main() {
  [[ $EUID -eq 0 ]] || die "нужен root"
  [[ $# -ge 1 ]] || die "использование: backup.sh <svc> [метка] | --all | secrets"
  if [[ "$REQUIRE_MOUNT" == "yes" ]] && ! mountpoint -q "$BACKUP_ROOT"; then
    notify "🧊 Бэкап не сделан: диск копий $BACKUP_ROOT не подключён
👉 Проверь сетевой диск: mountpoint $BACKUP_ROOT, потом sudo mount -a" backup-fail
    die "$BACKUP_ROOT не смонтирован"
  fi

  if [[ "$1" == "--all" ]]; then
    # Без if и ||: так внутри backup_all действует set -e, а код 1 завершает скрипт, как прежний exit 1.
    backup_all
  elif [[ "$1" == "secrets" ]]; then
    backup_secrets
    write_summary
  else
    backup_service "$1" "${2:-}"
    write_summary
  fi
}

# Тесты подключают файл через source ради отдельных функций: main только при прямом запуске.
[[ "${BASH_SOURCE[0]}" != "$0" ]] || main "$@"
