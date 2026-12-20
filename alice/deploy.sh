#!/usr/bin/env bash
# Деплой функции навыка в Yandex Cloud Functions. Запускать на компьютере после `yc init`.
# Повторный запуск создаёт новую версию функции, навык сразу начинает отвечать ею.
set -euo pipefail
cd "$(dirname "$0")"

NAME=${FUNCTION_NAME:-alice-voice}

command -v yc >/dev/null || { echo "нет yc: https://yandex.cloud/ru/docs/cli/quickstart" >&2; exit 1; }

if ! yc serverless function get --name "$NAME" >/dev/null 2>&1; then
  echo "== создаю функцию $NAME"
  yc serverless function create --name "$NAME" --description "Навык Алисы: голос" >/dev/null
fi

# В архив только код: тесты сборщику не нужны.
src=$(mktemp -d)
trap 'rm -rf "$src"' EXIT
cp skill/go.mod skill/index.go "$src"/
[ -f skill/go.sum ] && cp skill/go.sum "$src"/

echo "== собираю новую версию (до минуты)"
yc serverless function version create \
  --function-name "$NAME" \
  --runtime golang123 \
  --entrypoint index.Handler \
  --memory 128m \
  --execution-timeout 3s \
  --source-path "$src" >/dev/null

echo "== пробный вызов"
echo '{"version":"1.0","session":{"new":true},"request":{"command":"","original_utterance":""}}' |
  yc serverless function invoke --name "$NAME" --data-stdin
echo
echo "Готово. Функция: $NAME"
