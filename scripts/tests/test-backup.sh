#!/usr/bin/env bash
# Тесты scripts/backup.sh.
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=scripts/tests/helpers.sh
source "$HERE/helpers.sh"

# load_backup - окружение теста и подключение backup.sh. notify подменяется после source: lib.sh задаёт свой.
# Каждый вызов notify дописывает строку "событие|текст" в $TMP/notify.log.
load_backup() {
  setup
  mkdir -p "$TMP/backup"
  # shellcheck source=scripts/backup.sh
  source "$REPO_ROOT/scripts/backup.sh"
  notify() { printf '%s|%s\n' "${2:-}" "${1//$'\n'/ }" >>"$TMP/notify.log"; }
}

notify_calls() { [[ -f "$TMP/notify.log" ]] && wc -l <"$TMP/notify.log" | tr -d ' ' || echo 0; }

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

test_case T2_1_sourcing_backup_does_not_run_main_and_all_on_empty_is_noop T2_1_sourcing_backup_does_not_run_main_and_all_on_empty_is_noop
tests_done
