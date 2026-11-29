#!/usr/bin/env bash
# Отчёт о фидах Miniflux в служебный бот раз в неделю (homelab-check-feeds.timer): какие фиды с ошибками
# и какие давно молчат. Отключённые фиды не проверяются. Без MINIFLUX_API_KEY - одно напоминание и тишина.
set -euo pipefail
# shellcheck source=SCRIPTDIR/lib.sh
source "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/lib.sh"

# Дней без записей до "молчит". Каналы Telegram через RSSHub пишут почти каждый день: им хватает трёх.
SILENT_DAYS=30
SILENT_DAYS_TELEGRAM=3
# Строк с фидами в сообщении: длинный список в Telegram не читают.
REPORT_LINES=30

# feed_problems [FEEDS] - строка на каждый проблемный фид: "❌ <название>: <ошибка>" или "💤 <название>: ...".
# FEEDS - ответ /v1/feeds, без него запрашивается. Код miniflux_get передаётся как есть: 2 - нет ключа, 1 - сбой.
feed_problems() {
  local feeds=${1:-} id title url errors msg entries total published ts days limit now
  if [[ -z "$feeds" ]]; then
    feeds=$(miniflux_get /v1/feeds) || return
  fi
  now=$(date +%s)
  # Разделитель \x1f, а не табуляция: read склеивает подряд идущие табуляции, и пустое поле сдвинуло бы остальные.
  while IFS=$'\x1f' read -r id title url errors msg; do
    if [[ "$errors" -gt 0 ]]; then
      printf '❌ %s: %s\n' "$title" "$msg"
      continue
    fi
    entries=$(miniflux_get "/v1/feeds/$id/entries?limit=1&order=published_at&direction=desc") || return
    total=$(jq -r '.total' <<<"$entries" | tr -d '\r')
    if [[ "$total" == 0 ]]; then
      printf '💤 %s: нет записей\n' "$title"
      continue
    fi
    published=$(jq -r '.entries[0].published_at' <<<"$entries" | tr -d '\r')
    if ! ts=$(date -d "$published" +%s 2>/dev/null); then
      log "$title: не разобрал дату записи [$published], фид пропущен" >&2
      continue
    fi
    days=$(((now - ts) / 86400))
    limit=$SILENT_DAYS
    [[ "$url" != */telegram/* ]] || limit=$SILENT_DAYS_TELEGRAM
    if [[ "$days" -gt "$limit" ]]; then
      printf '💤 %s: %s дн без записей\n' "$title" "$days"
    fi
  done < <(jq -r '.[] | select(.disabled | not)
    | [.id, .title, .feed_url, .parsing_error_count, (.parsing_error_message // "")]
    | map(tostring | gsub("[\\s\u001f]+"; " ")) | join("\u001f")' <<<"$feeds" | tr -d '\r')
}

# run_check - собрать отчёт и отправить его. Код 1 - Miniflux не ответил; без ключа код 0: напоминание
# уже отправил (или пропустил как повтор) miniflux_get.
run_check() {
  local feeds problems sorted lines rc=0 total errors silent count text
  feeds=$(miniflux_get /v1/feeds) || rc=$?
  [[ $rc -ne 2 ]] || return 0
  if [[ $rc -eq 0 ]]; then
    problems=$(feed_problems "$feeds") || rc=$?
  fi
  if [[ $rc -ne 0 ]]; then
    notify "📰 Фиды Miniflux: Miniflux не ответил, отчёт не собран
👉 Подробности: journalctl -u homelab-check-feeds -n 50"
    return 1
  fi

  total=$(jq '[.[] | select(.disabled | not)] | length' <<<"$feeds" | tr -d '\r')
  errors=$(grep -c '^❌' <<<"$problems" || true)
  silent=$(grep -c '^💤' <<<"$problems" || true)
  count=$((errors + silent))
  if [[ $count -eq 0 ]]; then
    notify "📰 Фиды Miniflux: все $total в порядке"
    return 0
  fi
  # Сначала ошибки, потом молчащие: ошибку обычно можно исправить.
  sorted=$(grep '^❌' <<<"$problems" || true; grep '^💤' <<<"$problems" || true)
  # head не в конвейере: он закрыл бы канал раньше, и pipefail принял бы SIGPIPE у grep за сбой.
  lines=$(head -n "$REPORT_LINES" <<<"$sorted")
  text="📰 Фиды Miniflux: $errors с ошибками, $silent молчат (всего $total)
$lines"
  if [[ $count -gt $REPORT_LINES ]]; then
    text="$text
...и ещё $((count - REPORT_LINES))"
  fi
  notify "$text"
}

main() {
  [[ $EUID -eq 0 ]] || die "нужен root"
  run_check
}

# Тесты подключают файл через source ради отдельных функций: main только при прямом запуске.
[[ "${BASH_SOURCE[0]}" != "$0" ]] || main "$@"
