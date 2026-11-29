#!/usr/bin/env bash
# Тесты scripts/check-feeds.sh: API Miniflux подменяется заглушкой curl, ответы лежат файлами в $API.
# Тела заглушек пишутся в одинарных кавычках намеренно: переменные раскрывает сама заглушка при вызове.
# shellcheck disable=SC2016
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=scripts/tests/helpers.sh
source "$HERE/helpers.sh"

# stub_miniflux - curl отвечает файлом из $API по пути запроса; файл $API/fail даёт код 22, как curl -f на ошибку HTTP,
# файл $API/unauthorized - ответ 401 на отозванный ключ, нет файла записей фида - ответ 404.
stub_miniflux() {
  stub curl 'url=""
for a in "$@"; do case "$a" in http*) url=$a ;; esac; done
printf "%s\n" "$url" >>"$CURL_LOG"
if [ -e "$API/fail" ]; then echo "curl: (22) The requested URL returned error: 500" >&2; exit 22; fi
if [ -e "$API/unauthorized" ]; then echo "curl: (22) The requested URL returned error: 401" >&2; exit 22; fi
path=${url#*:8070}
case "$path" in
  /v1/feeds) cat "$API/feeds.json" ;;
  /v1/feeds/*/entries*)
    id=${path#/v1/feeds/}; id=${id%%/*}
    if [ ! -e "$API/entries-$id.json" ]; then echo "curl: (22) The requested URL returned error: 404" >&2; exit 22; fi
    cat "$API/entries-$id.json" ;;
  *) echo "curl: неожиданный путь $path" >&2; exit 22 ;;
esac'
}

# load_check [nokey] - окружение теста и подключение check-feeds.sh. notify подменяется после source.
# Вызов N пишет $TMP/notify/N.txt и N.event.
load_check() {
  setup
  export API="$TMP/api" CURL_LOG="$TMP/curl.log"
  mkdir -p "$API" "$TMP/notify"
  if [[ "${1:-}" == nokey ]]; then
    printf 'ADMIN_USERNAME=admin\n' >"$SECRETS_DIR/miniflux.env"
  else
    printf 'ADMIN_USERNAME=admin\nMINIFLUX_API_KEY=k123\n' >"$SECRETS_DIR/miniflux.env"
  fi
  stub_miniflux
  # shellcheck source=scripts/check-feeds.sh
  source "$REPO_ROOT/scripts/check-feeds.sh"
  notify() {
    local n
    n=$(find "$TMP/notify" -name '*.txt' | wc -l | tr -d ' ')
    n=$((n + 1))
    printf '%s\n' "$1" >"$TMP/notify/$n.txt"
    printf '%s' "${2:-}" >"$TMP/notify/$n.event"
  }
}

notify_count() { find "$TMP/notify" -name '*.txt' | wc -l | tr -d ' '; }

# ago ДНИ - дата записи со смещением +06:00, как отдаёт Miniflux.
ago() { date -u -d "@$(($(date +%s) - $1 * 86400 + 6 * 3600))" +%Y-%m-%dT%H:%M:%S+06:00; }

# add_feed ID TITLE URL ОШИБОК СООБЩЕНИЕ DISABLED ДНИ|none - фид в ответ /v1/feeds и его последняя запись.
add_feed() {
  local id=$1 title=$2 url=$3 errors=$4 msg=$5 disabled=$6 days=$7
  printf '{"id":%s,"title":"%s","feed_url":"%s","checked_at":"2026-11-29T10:00:00+06:00","parsing_error_count":%s,"parsing_error_message":"%s","disabled":%s,"category":{"title":"Новости"}}\n' \
    "$id" "$title" "$url" "$errors" "$msg" "$disabled" >>"$API/feeds.list"
  if [[ "$days" == none ]]; then
    printf '{"total":0,"entries":[]}\n' >"$API/entries-$id.json"
  else
    printf '{"total":1,"entries":[{"published_at":"%s"}]}\n' "$(ago "$days")" >"$API/entries-$id.json"
  fi
}

# feeds_ready - собирает $API/feeds.json из добавленных фидов.
feeds_ready() {
  { echo '['; paste -sd, "$API/feeds.list"; echo ']'; } >"$API/feeds.json"
}

T8_6_feed_with_errors_is_reported_once_and_disabled_feed_is_skipped() {
  load_check
  add_feed 1 "Хабр" "https://example.org/rss/habr" 3 "timeout" false 1
  add_feed 2 "Отключённый" "https://example.org/rss/off" 5 "gone" true 1
  feeds_ready
  local out
  out=$(feed_problems | tr -d '\r')
  assert_eq 1 "$(grep -c 'Хабр' <<<"$out")" "строк про Хабр: $out"
  assert_contains "$(grep 'Хабр' <<<"$out")" "timeout"
  [[ "$out" != *"Отключённый"* ]] || _fail "отключённый фид в выводе: $out"
}

T8_7_silent_feeds_use_30_days_and_3_days_for_telegram() {
  load_check
  add_feed 1 "Old40" "https://example.org/rss/old" 0 "" false 40
  add_feed 2 "Fresh10" "https://example.org/rss/fresh" 0 "" false 10
  add_feed 3 "TgA" "https://rsshub.local/telegram/channel/a" 0 "" false 4
  add_feed 4 "TgB" "https://rsshub.local/telegram/channel/b" 0 "" false 2
  add_feed 5 "Empty" "https://example.org/rss/empty" 0 "" false none
  feeds_ready
  local out
  out=$(feed_problems | tr -d '\r')
  assert_eq 3 "$(grep -c . <<<"$out")" "число строк: $out"
  # Число дней с разделителями: "40" есть и в самом названии Old40.
  assert_contains "$(grep 'Old40' <<<"$out")" ": 40 дн"
  assert_contains "$(grep 'TgA' <<<"$out")" ": 4 дн"
  assert_contains "$(grep 'Empty' <<<"$out")" "нет записей"
  [[ "$out" != *Fresh10* ]] || _fail "фид 10 дней в выводе: $out"
  [[ "$out" != *TgB* ]] || _fail "канал 2 дня в выводе: $out"
}

T8_8_miniflux_down_returns_1_and_notifies() {
  load_check
  touch "$API/fail"
  local rc=0
  run_check >/dev/null 2>&1 || rc=$?
  assert_eq 1 "$rc" "код run_check"
  assert_eq 1 "$(notify_count)" "вызовов notify"
  assert_contains "$(cat "$TMP/notify/1.txt")" "Miniflux"
  assert_contains "$(cat "$TMP/notify/1.txt")" "не ответил"
}

T8_9_all_feeds_fine_gives_short_report() {
  load_check
  add_feed 1 "A" "https://example.org/rss/a" 0 "" false 1
  add_feed 2 "B" "https://example.org/rss/b" 0 "" false 2
  add_feed 3 "C" "https://example.org/rss/c" 0 "" false 3
  feeds_ready
  local rc=0
  run_check >/dev/null 2>&1 || rc=$?
  assert_eq 0 "$rc" "код run_check"
  assert_eq 1 "$(notify_count)" "вызовов notify"
  assert_contains "$(cat "$TMP/notify/1.txt")" "📰 Фиды Miniflux: все 3 в порядке"
}

T8_10_report_is_cut_to_30_lines_with_remainder() {
  load_check
  local i
  for i in $(seq 1 45); do
    add_feed "$i" "Feed$i" "https://example.org/rss/$i" 2 "boom" false 1
  done
  feeds_ready
  local rc=0 text
  run_check >/dev/null 2>&1 || rc=$?
  assert_eq 0 "$rc" "код run_check"
  assert_eq 1 "$(notify_count)" "вызовов notify"
  text=$(cat "$TMP/notify/1.txt")
  assert_contains "$(head -n 1 <<<"$text")" "45 с ошибками" "первая строка"
  assert_eq 30 "$(grep -c '^❌' <<<"$text")" "строк с фидами"
  assert_contains "$text" "...и ещё 15"
}

T8_11_without_key_exits_0_with_one_reminder_and_no_report() {
  load_check nokey
  local rc1=0 rc2=0
  run_check >/dev/null 2>&1 || rc1=$?
  run_check >/dev/null 2>&1 || rc2=$?
  assert_eq 0 "$rc1" "код первого запуска"
  assert_eq 0 "$rc2" "код второго запуска"
  assert_eq 1 "$(notify_count)" "вызовов notify"
  assert_contains "$(cat "$TMP/notify/1.txt")" "MINIFLUX_API_KEY"
  [[ "$(cat "$TMP/notify/1.txt")" != *"📰 Фиды Miniflux"* ]] || _fail "отчёт отправлен без ключа"
  assert_no_file "$CURL_LOG"
}

T8_12_long_report_fits_telegram_limit_with_remainder() {
  load_check
  local i msg
  for i in $(seq 1 40); do
    msg="This website is unreachable (original error: Get https://feed$i.example.org/rss/all/very/long/path: dial tcp: lookup feed$i.example.org on 127.0.0.11:53: no such host, сервер не найден)"
    add_feed "$i" "Длинное название фида номер $i" "https://feed$i.example.org/rss" 3 "$msg" false 1
  done
  feeds_ready
  local rc=0 text last shown
  run_check >/dev/null 2>&1 || rc=$?
  assert_eq 0 "$rc" "код run_check"
  assert_eq 1 "$(notify_count)" "вызовов notify"
  text=$(cat "$TMP/notify/1.txt")
  [[ ${#text} -le 4096 ]] || _fail "длина отчёта ${#text} больше 4096"
  assert_contains "$(head -n 1 <<<"$text")" "40 с ошибками" "первая строка"
  shown=$(grep -c '^❌' <<<"$text" || true)
  [[ "$shown" -ge 1 ]] || _fail "в отчёте нет ни одного фида"
  last=$(tail -n 1 <<<"$text")
  assert_eq "...и ещё $((40 - shown))" "$last" "последняя строка"
}

T8_13_failed_entries_request_marks_feed_and_keeps_report() {
  load_check
  add_feed 1 "Fine" "https://example.org/rss/fine" 0 "" false 1
  add_feed 2 "Gone" "https://example.org/rss/gone" 0 "" false 1
  add_feed 3 "Broken" "https://example.org/rss/broken" 2 "timeout" false 1
  rm "$API/entries-2.json"
  feeds_ready
  local rc=0 text
  run_check >/dev/null 2>&1 || rc=$?
  assert_eq 0 "$rc" "код run_check"
  assert_eq 1 "$(notify_count)" "вызовов notify"
  text=$(cat "$TMP/notify/1.txt")
  assert_contains "$text" "❌ Gone: не удалось проверить"
  assert_contains "$text" "❌ Broken: timeout"
  [[ "$text" != *"не ответил"* ]] || _fail "отчёт заменён сообщением о сбое: $text"
  [[ "$text" != *Fine* ]] || _fail "исправный фид в отчёте: $text"
}

T8_14_rejected_key_gives_key_message_not_miniflux_down() {
  load_check
  touch "$API/unauthorized"
  local rc=0 text
  run_check >/dev/null 2>&1 || rc=$?
  assert_eq 1 "$rc" "код run_check"
  assert_eq 1 "$(notify_count)" "вызовов notify"
  text=$(cat "$TMP/notify/1.txt")
  assert_contains "$text" "MINIFLUX_API_KEY"
  assert_contains "$text" "отозван"
  [[ "$text" != *"не ответил"* ]] || _fail "401 описан как недоступность: $text"
}

test_case T8_6_feed_with_errors_is_reported_once_and_disabled_feed_is_skipped T8_6_feed_with_errors_is_reported_once_and_disabled_feed_is_skipped
test_case T8_7_silent_feeds_use_30_days_and_3_days_for_telegram T8_7_silent_feeds_use_30_days_and_3_days_for_telegram
test_case T8_8_miniflux_down_returns_1_and_notifies T8_8_miniflux_down_returns_1_and_notifies
test_case T8_9_all_feeds_fine_gives_short_report T8_9_all_feeds_fine_gives_short_report
test_case T8_10_report_is_cut_to_30_lines_with_remainder T8_10_report_is_cut_to_30_lines_with_remainder
test_case T8_11_without_key_exits_0_with_one_reminder_and_no_report T8_11_without_key_exits_0_with_one_reminder_and_no_report
test_case T8_12_long_report_fits_telegram_limit_with_remainder T8_12_long_report_fits_telegram_limit_with_remainder
test_case T8_13_failed_entries_request_marks_feed_and_keeps_report T8_13_failed_entries_request_marks_feed_and_keeps_report
test_case T8_14_rejected_key_gives_key_message_not_miniflux_down T8_14_rejected_key_gives_key_message_not_miniflux_down
tests_done
