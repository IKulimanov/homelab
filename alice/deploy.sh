#!/usr/bin/env bash
# Деплой функции навыка в Yandex Cloud Functions. Запускать на компьютере после `yc init` и ./setup-ydb.sh.
# Повторный запуск создаёт новую версию функции, навык сразу начинает отвечать ею.
set -euo pipefail
cd "$(dirname "$0")"

NAME=${FUNCTION_NAME:-alice-voice}
DB=${YDB_NAME:-alice-voice-db}
SA=${SA_NAME:-alice-voice-sa}

command -v yc >/dev/null || { echo "нет yc: https://yandex.cloud/ru/docs/cli/quickstart" >&2; exit 1; }

field() { sed -n "s/^$1: *//p" | tr -d '"\r'; }
endpoint=$(yc ydb database get --name "$DB" | field document_api_endpoint)
sa_id=$(yc iam service-account get --name "$SA" | field id)
[ -n "$endpoint" ] && [ -n "$sa_id" ] || { echo "нет базы $DB или аккаунта $SA: запусти ./setup-ydb.sh" >&2; exit 1; }

if ! yc serverless function get --name "$NAME" >/dev/null 2>&1; then
  echo "== создаю функцию $NAME"
  yc serverless function create --name "$NAME" --description "Навык Алисы: голос" >/dev/null
fi

# В архив только код: тесты сборщику не нужны.
src=$(mktemp -d)
trap 'rm -rf "$src"' EXIT
cp skill/go.mod skill/*.go "$src"/
rm -f "$src"/*_test.go
[ -f skill/go.sum ] && cp skill/go.sum "$src"/

echo "== собираю новую версию (до минуты)"
yc serverless function version create \
  --function-name "$NAME" \
  --runtime golang123 \
  --entrypoint index.Handler \
  --memory 128m \
  --execution-timeout 4s \
  --service-account-id "$sa_id" \
  --environment "DOCAPI_ENDPOINT=$endpoint" \
  --source-path "$src" >/dev/null

echo "== пробный вызов"
echo '{"version":"1.0","session":{"new":true},"request":{"command":"","original_utterance":""}}' |
  yc serverless function invoke --name "$NAME" --data-stdin
echo
echo "Готово. Функция: $NAME"
