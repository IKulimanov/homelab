# Помощники тестов bash. Подключается через source, сам не запускается.
# shellcheck shell=bash

TESTS_FAILED=0
TESTS_PASSED=0

# setup - временное окружение теста. Вызывать внутри кейса (он идёт в подоболочке), чтобы переменные не утекали.
setup() {
  TMP=$(mktemp -d)
  trap 'rm -rf "$TMP"' EXIT
  REPO_ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
  export SRV_DIR="$TMP/srv" SECRETS_DIR="$TMP/secrets" STATE_DIR="$TMP/state" HOMELAB_DIR="$REPO_ROOT"
  export HOMELAB_ENV="$TMP/homelab.env"
  mkdir -p "$SRV_DIR" "$SECRETS_DIR" "$STATE_DIR" "$TMP/bin"
  printf 'BACKUP_ROOT=%s\nBACKUP_REQUIRE_MOUNT=no\n' "$TMP/backup" >"$HOMELAB_ENV"
  export PATH="$TMP/bin:$PATH"
}

# stub NAME BODY - исполняемая заглушка внешней команды в $TMP/bin.
stub() {
  printf '#!/usr/bin/env bash\n%s\n' "$2" >"$TMP/bin/$1"
  chmod +x "$TMP/bin/$1"
}

_fail() { printf '    %s\n' "$*" >&2; exit 1; }

assert_eq() {
  [[ "$1" == "$2" ]] || _fail "ожидалось [$1], получено [$2]${3:+ ($3)}"
}

assert_contains() {
  [[ "$1" == *"$2"* ]] || _fail "в [$1] нет [$2]${3:+ ($3)}"
}

assert_file() { [[ -e "$1" ]] || _fail "нет файла $1"; }
assert_no_file() { [[ ! -e "$1" ]] || _fail "файл есть: $1"; }

# test_case NAME FUNC - кейс идёт в подоболочке: упавшая проверка завершает только его.
test_case() {
  local name=$1 func=$2
  if ( "$func" ); then
    TESTS_PASSED=$((TESTS_PASSED + 1))
    echo "ok $name"
  else
    TESTS_FAILED=$((TESTS_FAILED + 1))
    echo "FAIL $name"
  fi
}

# tests_done - итог файла; код 1, если упал хоть один кейс.
tests_done() {
  echo "итог файла: $TESTS_PASSED прошло, $TESTS_FAILED упало"
  [[ "$TESTS_FAILED" -eq 0 ]]
}
