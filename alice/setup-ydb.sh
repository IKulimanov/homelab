#!/usr/bin/env bash
# Создаёт в Yandex Cloud всё, что нужно навыку для хранения фраз: базу YDB, сервисный аккаунт и таблицу.
# Запускать на компьютере после `yc init`. Повторный запуск ничего не пересоздаёт.
set -euo pipefail

DB=${YDB_NAME:-alice-voice-db}
SA=${SA_NAME:-alice-voice-sa}
TABLE=phrases

command -v yc >/dev/null || { echo "нет yc: https://yandex.cloud/ru/docs/cli/quickstart" >&2; exit 1; }

# yc печатает YAML; нужное поле лежит на верхнем уровне.
field() { sed -n "s/^$1: *//p" | tr -d '"\r'; }

if ! yc ydb database get --name "$DB" >/dev/null 2>&1; then
  echo "== создаю базу $DB"
  # Лимиты держат расход внутри бесплатного объёма: он общий на всё облако.
  yc ydb database create --name "$DB" --description "Навык Алисы: фразы" \
    --serverless --sls-enable-throttling-rcu --sls-throttling-rcu 10 \
    --sls-provisioned-rcu 0 --sls-storage-size 1GB >/dev/null
fi

if ! yc iam service-account get --name "$SA" >/dev/null 2>&1; then
  echo "== создаю сервисный аккаунт $SA"
  yc iam service-account create --name "$SA" --description "Навык Алисы: чтение фраз" >/dev/null
fi
sa_id=$(yc iam service-account get --name "$SA" | field id)

if ! yc ydb database list-access-bindings --name "$DB" | grep -q "$sa_id"; then
  echo "== даю $SA чтение базы $DB"
  yc ydb database add-access-binding --name "$DB" --role ydb.viewer --service-account-id "$sa_id" >/dev/null
fi

endpoint=$(yc ydb database get --name "$DB" | field document_api_endpoint)
[ -n "$endpoint" ] || { echo "у базы $DB нет адреса Document API" >&2; exit 1; }
token=$(yc iam create-token)

# Токен идёт через stdin: в аргументах curl его было бы видно в списке процессов.
docapi() {
  curl -sS -m 20 -H @- -H "X-Amz-Target: DynamoDB_20120810.$1" -H "Content-Type: application/json" \
    --data "$2" "$endpoint" <<<"Authorization: Bearer $token"
}

status() { docapi DescribeTable "{\"TableName\":\"$TABLE\"}" | grep -o '"TableStatus":"[A-Z]*"' || true; }

if [ -z "$(status)" ]; then
  echo "== создаю таблицу $TABLE"
  docapi CreateTable "{\"TableName\":\"$TABLE\",
    \"AttributeDefinitions\":[{\"AttributeName\":\"feed\",\"AttributeType\":\"S\"},{\"AttributeName\":\"id\",\"AttributeType\":\"S\"}],
    \"KeySchema\":[{\"AttributeName\":\"feed\",\"KeyType\":\"HASH\"},{\"AttributeName\":\"id\",\"KeyType\":\"RANGE\"}]}"
  echo
fi
for _ in $(seq 20); do
  [ "$(status)" = '"TableStatus":"ACTIVE"' ] && break
  sleep 1
done
[ "$(status)" = '"TableStatus":"ACTIVE"' ] || { echo "таблица $TABLE не стала ACTIVE" >&2; exit 1; }

echo "Готово. Строка для alice/.env:"
echo "DOCAPI_ENDPOINT=$endpoint"
