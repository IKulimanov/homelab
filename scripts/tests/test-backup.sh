#!/usr/bin/env bash
# Тесты scripts/backup.sh.
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=scripts/tests/helpers.sh
source "$HERE/helpers.sh"

DUMP_SQL='-- PostgreSQL database dump
CREATE TABLE feeds (id int);
-- PostgreSQL database dump complete'

# load_backup - окружение теста и подключение backup.sh. notify подменяется после source: lib.sh задаёт свой.
# Каждый вызов notify дописывает строку "событие|текст" в $TMP/notify.log.
load_backup() {
  setup
  mkdir -p "$TMP/backup"
  # shellcheck source=scripts/backup.sh
  source "$REPO_ROOT/scripts/backup.sh"
  notify() { printf '%s|%s\n' "${2:-}" "${1//$'\n'/ }" >>"$TMP/notify.log"; }
}

notify_calls() {
  if [[ -f "$TMP/notify.log" ]]; then wc -l <"$TMP/notify.log" | tr -d ' '; else echo 0; fi
}

make_pg() {
  mkdir -p "$SRV_DIR/$1/data/18/docker"
  touch "$SRV_DIR/$1/data/18/docker/PG_VERSION"
}

# stub_docker_dump - docker, который на "exec <контейнер> ..." печатает SQL, а контейнеру $1 (если задан) отказывает.
stub_docker_dump() {
  stub docker "printf '%s\n' \"\$*\" >>\"$TMP/docker.log\"
if [[ \"\$1\" == exec && \"\$2\" == \"${1:-}\" ]]; then exit 1; fi
printf '%s\n' '$DUMP_SQL'"
}

T2_1_sourcing_backup_does_not_run_main_and_all_on_empty_is_noop() {
  load_backup
  mkdir -p "$SRV_DIR/panel/data"
  local rc=0 out
  out=$(backup_all 2>&1) || rc=$?
  assert_eq 0 "$rc" "код backup_all"
  [[ "$out" != *"нужен root"* ]] || _fail "main запустился при source: $out"
  assert_eq 0 "$(find "$BACKUP_ROOT" -type f | wc -l | tr -d ' ')" "файлов в BACKUP_ROOT"
  assert_eq "[]" "$(tr -d '\r\n ' <"$STATE_DIR/backups.json")" "backups.json"
  assert_eq 0 "$(notify_calls)" "вызовов notify"
}

T3_1_pg_dump_is_gzipped_with_tag_and_no_temp_files() {
  load_backup
  make_pg miniflux-db
  stub_docker_dump
  backup_service miniflux-db pre-update
  local dir="$BACKUP_ROOT/miniflux-db" files
  files=$(find "$dir" -type f)
  assert_eq 1 "$(printf '%s\n' "$files" | grep -c .)" "файлов в каталоге: $files"
  [[ "$(basename "$files")" =~ ^miniflux-db-$(date +%F)-pre-update-[0-9]{6}\.sql\.gz$ ]] || _fail "имя файла: $files"
  gzip -t "$files" || _fail "gzip -t не прошёл"
  assert_eq "$DUMP_SQL" "$(gzip -dc "$files")" "содержимое дампа"
  assert_contains "$(cat "$TMP/docker.log")" "exec miniflux-db" "вызов docker"
}

T3_2_pg_dump_failure_dies_and_leaves_no_file() {
  load_backup
  make_pg miniflux-db
  stub docker 'exit 1'
  local rc=0 err
  err=$( ( backup_service miniflux-db ) 2>&1 >/dev/null ) || rc=$?
  [[ "$rc" -ne 0 ]] || _fail "код 0 при сбое docker"
  assert_contains "$err" "miniflux-db"
  assert_contains "$err" "pg_dump"
  assert_eq 0 "$(find "$BACKUP_ROOT/miniflux-db" -type f 2>/dev/null | wc -l | tr -d ' ')" "файлов в каталоге копий"
}

T3_3_truncated_dump_fails_and_leaves_no_sql_gz() {
  load_backup
  make_pg miniflux-db
  stub docker "printf '%s\n' '-- PostgreSQL database dump' 'CREATE TABLE feeds (id int);'"
  local rc=0
  ( backup_service miniflux-db ) >/dev/null 2>&1 || rc=$?
  [[ "$rc" -ne 0 ]] || _fail "код 0 при оборванном дампе"
  # Все файлы, а не только .sql.gz: брошенный временный .miniflux-db.* тоже не должен остаться.
  assert_eq 0 "$(find "$BACKUP_ROOT/miniflux-db" -type f 2>/dev/null | wc -l | tr -d ' ')" "файлов в каталоге копий"
}

T3_8_interrupted_dump_leaves_no_temp_file() {
  load_backup
  make_pg miniflux-db
  # Остановка юнита во время pg_dump: systemd шлёт SIGTERM, здесь его получает оболочка, которая ждёт дамп.
  stub docker "printf '%s\n' '-- PostgreSQL database dump'
kill -TERM \"\$PPID\""
  local rc=0
  ( backup_service miniflux-db ) >/dev/null 2>&1 || rc=$?
  [[ "$rc" -ne 0 ]] || _fail "код 0 при прерванном дампе"
  # gzip может дописывать файл и после сигнала: ждём, пока он закроется и исчезнет.
  for _ in $(seq 1 30); do
    [[ -n "$(find "$BACKUP_ROOT/miniflux-db" -type f 2>/dev/null)" ]] || break
    sleep 0.1
  done
  assert_eq 0 "$(find "$BACKUP_ROOT/miniflux-db" -type f 2>/dev/null | wc -l | tr -d ' ')" "файлов в каталоге копий"
}

T3_4_prune_removes_only_old_dump() {
  load_backup
  make_pg miniflux-db
  echo "BACKUP_KEEP_DAYS=30" >>"$HOMELAB_ENV"
  # Переменные backup.sh читаются при source, поэтому порог задаётся напрямую.
  KEEP_DAYS=30
  local dir="$BACKUP_ROOT/miniflux-db"
  mkdir -p "$dir"
  : >"$dir/miniflux-db-2026-10-01.sql.gz"
  : >"$dir/miniflux-db-2026-11-27.sql.gz"
  touch -d '40 days ago' "$dir/miniflux-db-2026-10-01.sql.gz"
  touch -d '2 days ago' "$dir/miniflux-db-2026-11-27.sql.gz"
  prune_service miniflux-db
  assert_no_file "$dir/miniflux-db-2026-10-01.sql.gz"
  assert_file "$dir/miniflux-db-2026-11-27.sql.gz"
}

T3_5_prune_keeps_foreign_file() {
  load_backup
  make_pg miniflux-db
  KEEP_DAYS=30
  local dir="$BACKUP_ROOT/miniflux-db"
  mkdir -p "$dir"
  : >"$dir/manual-export.sql.gz"
  touch -d '40 days ago' "$dir/manual-export.sql.gz"
  prune_service miniflux-db
  assert_file "$dir/manual-export.sql.gz"
}

T3_6_summary_lists_sql_gz_and_skips_legacy() {
  load_backup
  mkdir -p "$BACKUP_ROOT/miniflux-db" "$BACKUP_ROOT/legacy"
  head -c 20 /dev/zero >"$BACKUP_ROOT/miniflux-db/miniflux-db-2026-11-29.sql.gz"
  : >"$BACKUP_ROOT/legacy/old.sql.gz"
  write_summary
  local json="$STATE_DIR/backups.json"
  assert_eq "miniflux-db-2026-11-29.sql.gz 20" \
    "$(jq -r '.[] | select(.svc == "miniflux-db") | "\(.file) \(.size)"' "$json" | tr -d '\r')" "запись miniflux-db"
  assert_eq 0 "$(jq '[.[] | select(.svc == "legacy")] | length' "$json" | tr -d '\r')" "записей legacy"
}

T3_7_one_failed_pg_does_not_stop_others_and_notifies_once() {
  load_backup
  make_pg aaa-db
  make_pg miniflux-db
  stub_docker_dump aaa-db
  local rc=0
  ( backup_all ) >/dev/null 2>&1 || rc=$?
  assert_eq 1 "$rc" "код backup_all"
  assert_eq 1 "$(find "$BACKUP_ROOT/miniflux-db" -name '*.sql.gz' | wc -l | tr -d ' ')" "дамп miniflux-db"
  assert_eq 1 "$(notify_calls)" "вызовов notify"
  assert_contains "$(cat "$TMP/notify.log")" "backup-fail|"
  assert_contains "$(cat "$TMP/notify.log")" "aaa-db"
}

test_case T2_1_sourcing_backup_does_not_run_main_and_all_on_empty_is_noop T2_1_sourcing_backup_does_not_run_main_and_all_on_empty_is_noop
test_case T3_1_pg_dump_is_gzipped_with_tag_and_no_temp_files T3_1_pg_dump_is_gzipped_with_tag_and_no_temp_files
test_case T3_2_pg_dump_failure_dies_and_leaves_no_file T3_2_pg_dump_failure_dies_and_leaves_no_file
test_case T3_3_truncated_dump_fails_and_leaves_no_sql_gz T3_3_truncated_dump_fails_and_leaves_no_sql_gz
test_case T3_4_prune_removes_only_old_dump T3_4_prune_removes_only_old_dump
test_case T3_5_prune_keeps_foreign_file T3_5_prune_keeps_foreign_file
test_case T3_6_summary_lists_sql_gz_and_skips_legacy T3_6_summary_lists_sql_gz_and_skips_legacy
test_case T3_7_one_failed_pg_does_not_stop_others_and_notifies_once T3_7_one_failed_pg_does_not_stop_others_and_notifies_once
test_case T3_8_interrupted_dump_leaves_no_temp_file T3_8_interrupted_dump_leaves_no_temp_file
tests_done
