#!/usr/bin/env bash
# Тесты scripts/export-opml.sh: /v1/export подменяется заглушкой curl, ответ лежит файлом $API/export.
# Тела заглушек пишутся в одинарных кавычках намеренно: переменные раскрывает сама заглушка при вызове.
# shellcheck disable=SC2016
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=scripts/tests/helpers.sh
source "$HERE/helpers.sh"

OPML='<?xml version="1.0" encoding="UTF-8"?>
<opml version="2.0">
<body><outline text="Хабр" xmlUrl="https://example.org/rss/habr"/></body>
</opml>'

# load_export [nokey] [mount] - окружение теста и подключение export-opml.sh. Ключ и требование монтирования
# задаются до source: скрипт читает их при подключении. notify подменяется после source.
# Вызов N пишет $TMP/notify/N.txt и N.event.
load_export() {
  setup
  export API="$TMP/api" CURL_LOG="$TMP/curl.log"
  mkdir -p "$API" "$TMP/notify"
  if [[ "${1:-}" == nokey ]]; then
    printf 'ADMIN_USERNAME=admin\n' >"$SECRETS_DIR/miniflux.env"
  else
    printf 'ADMIN_USERNAME=admin\nMINIFLUX_API_KEY=k123\n' >"$SECRETS_DIR/miniflux.env"
  fi
  if [[ "${2:-}" == mount ]]; then
    printf 'BACKUP_ROOT=%s\nBACKUP_REQUIRE_MOUNT=yes\n' "$TMP/backup" >"$HOMELAB_ENV"
    stub mountpoint 'exit 1'
  fi
  # Файл $API/unauthorized - ответ 401 на отозванный ключ, как его печатает curl -f.
  stub curl 'printf "%s\n" "$*" >>"$CURL_LOG"
if [ -e "$API/unauthorized" ]; then echo "curl: (22) The requested URL returned error: 401" >&2; exit 22; fi
cat "$API/export"'
  # shellcheck source=scripts/export-opml.sh
  source "$REPO_ROOT/scripts/export-opml.sh"
  notify() {
    local n
    n=$(find "$TMP/notify" -name '*.txt' | wc -l | tr -d ' ')
    n=$((n + 1))
    printf '%s\n' "$1" >"$TMP/notify/$n.txt"
    printf '%s' "${2:-}" >"$TMP/notify/$n.event"
  }
}

notify_count() { find "$TMP/notify" -name '*.txt' | wc -l | tr -d ' '; }

T9_1_export_saves_opml_with_private_mode_and_no_temp_files() {
  load_export
  printf '%s\n' "$OPML" >"$API/export"
  local rc=0 dir="$TMP/backup/miniflux" file
  run_export >/dev/null 2>&1 || rc=$?
  assert_eq 0 "$rc" "код run_export"
  file="$dir/feeds-$(date +%F).opml"
  assert_file "$file"
  assert_eq "$OPML" "$(cat "$file")" "содержимое"
  assert_eq 600 "$(stat -c %a "$file")" "права"
  assert_eq 1 "$(find "$dir" -type f | wc -l | tr -d ' ')" "файлов в каталоге"
  assert_eq 0 "$(notify_count)" "вызовов notify"
}

T9_2_non_opml_answer_fails_and_notifies_backup_fail() {
  load_export
  printf '<html><body>Войти в Miniflux</body></html>\n' >"$API/export"
  local rc=0
  run_export >/dev/null 2>&1 || rc=$?
  assert_eq 1 "$rc" "код run_export"
  assert_eq 0 "$(find "$TMP/backup/miniflux" -name '*.opml' 2>/dev/null | wc -l | tr -d ' ')" "файлов .opml"
  assert_eq 1 "$(notify_count)" "вызовов notify"
  assert_eq "backup-fail" "$(cat "$TMP/notify/1.event")" "событие"
}

T9_3_unmounted_backup_disk_fails_before_any_request() {
  load_export key mount
  printf '%s\n' "$OPML" >"$API/export"
  local rc=0
  run_export >/dev/null 2>&1 || rc=$?
  assert_eq 1 "$rc" "код run_export"
  assert_no_file "$CURL_LOG"
  assert_eq 1 "$(notify_count)" "вызовов notify"
  assert_contains "$(cat "$TMP/notify/1.txt")" "$TMP/backup"
}

T9_4_prune_removes_only_old_feeds_opml() {
  load_export
  printf '%s\n' "$OPML" >"$API/export"
  local dir="$TMP/backup/miniflux"
  mkdir -p "$dir"
  : >"$dir/feeds-2026-09-01.opml"
  : >"$dir/feeds-2026-11-22.opml"
  : >"$dir/notes.opml"
  touch -d '60 days ago' "$dir/feeds-2026-09-01.opml" "$dir/notes.opml"
  touch -d '7 days ago' "$dir/feeds-2026-11-22.opml"
  local rc=0
  run_export >/dev/null 2>&1 || rc=$?
  assert_eq 0 "$rc" "код run_export"
  assert_no_file "$dir/feeds-2026-09-01.opml"
  assert_file "$dir/feeds-2026-11-22.opml"
  assert_file "$dir/notes.opml"
  assert_file "$dir/feeds-$(date +%F).opml"
}

T9_7_without_key_exits_0_with_one_reminder_and_no_backup_fail() {
  load_export nokey
  local rc1=0 rc2=0
  run_export >/dev/null 2>&1 || rc1=$?
  run_export >/dev/null 2>&1 || rc2=$?
  assert_eq 0 "$rc1" "код первого запуска"
  assert_eq 0 "$rc2" "код второго запуска"
  assert_eq 1 "$(notify_count)" "вызовов notify"
  assert_contains "$(cat "$TMP/notify/1.txt")" "MINIFLUX_API_KEY"
  [[ "$(cat "$TMP/notify/1.event")" != "backup-fail" ]] || _fail "событие backup-fail без ключа"
  assert_no_file "$CURL_LOG"
  assert_eq 0 "$(find "$TMP/backup/miniflux" -name '*.opml' 2>/dev/null | wc -l | tr -d ' ')" "файлов .opml"
}

T9_8_rejected_key_fails_with_key_message() {
  load_export
  touch "$API/unauthorized"
  local rc=0 text
  run_export >/dev/null 2>&1 || rc=$?
  assert_eq 1 "$rc" "код run_export"
  assert_eq 1 "$(notify_count)" "вызовов notify"
  assert_eq "backup-fail" "$(cat "$TMP/notify/1.event")" "событие"
  text=$(cat "$TMP/notify/1.txt")
  assert_contains "$text" "MINIFLUX_API_KEY"
  assert_contains "$text" "отозван"
  [[ "$text" != *"не ответил"* ]] || _fail "401 описан как недоступность: $text"
  assert_eq 0 "$(find "$TMP/backup/miniflux" -type f | wc -l | tr -d ' ')" "файлов в каталоге"
}

test_case T9_1_export_saves_opml_with_private_mode_and_no_temp_files T9_1_export_saves_opml_with_private_mode_and_no_temp_files
test_case T9_2_non_opml_answer_fails_and_notifies_backup_fail T9_2_non_opml_answer_fails_and_notifies_backup_fail
test_case T9_3_unmounted_backup_disk_fails_before_any_request T9_3_unmounted_backup_disk_fails_before_any_request
test_case T9_4_prune_removes_only_old_feeds_opml T9_4_prune_removes_only_old_feeds_opml
test_case T9_7_without_key_exits_0_with_one_reminder_and_no_backup_fail T9_7_without_key_exits_0_with_one_reminder_and_no_backup_fail
test_case T9_8_rejected_key_fails_with_key_message T9_8_rejected_key_fails_with_key_message
tests_done
