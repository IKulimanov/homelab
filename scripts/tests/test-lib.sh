#!/usr/bin/env bash
# Тесты scripts/lib.sh.
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=scripts/tests/helpers.sh
source "$HERE/helpers.sh"

# load_lib - окружение теста и подключение lib.sh (переменные lib.sh берёт из окружения setup).
load_lib() {
  setup
  # shellcheck source=scripts/lib.sh
  source "$REPO_ROOT/scripts/lib.sh"
}

T1_3_postgres_dir_is_db_and_postgres() {
  load_lib
  mkdir -p "$SRV_DIR/miniflux-db/data/18/docker"
  touch "$SRV_DIR/miniflux-db/data/18/docker/PG_VERSION"
  local rc=0
  has_db miniflux-db || rc=$?
  assert_eq 0 "$rc" "has_db"
  rc=0
  is_postgres miniflux-db || rc=$?
  assert_eq 0 "$rc" "is_postgres"
}

T1_4_sqlite_dir_is_db_not_postgres() {
  load_lib
  mkdir -p "$SRV_DIR/budget-bot/data"
  touch "$SRV_DIR/budget-bot/data/budget.db"
  local rc=0
  has_db budget-bot || rc=$?
  assert_eq 0 "$rc" "has_db"
  rc=0
  is_postgres budget-bot || rc=$?
  assert_eq 1 "$rc" "is_postgres"
}

T1_5_empty_or_missing_dir_has_no_db_and_is_silent() {
  load_lib
  mkdir -p "$SRV_DIR/dozzle/data"
  local svc rc err
  for svc in dozzle ghost; do
    rc=0
    err=$(has_db "$svc" 2>&1 >/dev/null) || rc=$?
    assert_eq 1 "$rc" "has_db $svc"
    assert_eq "" "$err" "stderr has_db $svc"
    rc=0
    err=$(is_postgres "$svc" 2>&1 >/dev/null) || rc=$?
    assert_eq 1 "$rc" "is_postgres $svc"
    assert_eq "" "$err" "stderr is_postgres $svc"
  done
}

T1_6_pre_update_dbs_includes_postgres_dependency() {
  load_lib
  local model='{"services":{"miniflux":{"depends_on":{"miniflux-db":{"condition":"service_healthy"}}},"miniflux-db":{}}}'
  mkdir -p "$SRV_DIR/miniflux-db/data/18/docker" "$SRV_DIR/miniflux/data"
  touch "$SRV_DIR/miniflux-db/data/18/docker/PG_VERSION"
  local out
  out=$(pre_update_dbs miniflux "$model")
  assert_eq "miniflux-db" "$out" "для miniflux"
  out=$(pre_update_dbs miniflux-db "$model")
  assert_eq "miniflux-db" "$out" "для miniflux-db"
}

T1_7_pre_update_dbs_own_sqlite_only_and_ignores_plain_dependency() {
  load_lib
  local model='{"services":{"budget-bot":{},"panel":{"depends_on":{"dozzle":{"condition":"service_started"}}},"dozzle":{}}}'
  mkdir -p "$SRV_DIR/budget-bot/data" "$SRV_DIR/dozzle/data"
  touch "$SRV_DIR/budget-bot/data/budget.db"
  local out rc=0
  out=$(pre_update_dbs budget-bot "$model") || rc=$?
  assert_eq 0 "$rc" "код budget-bot"
  assert_eq "budget-bot" "$out"
  rc=0
  out=$(pre_update_dbs panel "$model") || rc=$?
  assert_eq 0 "$rc" "код panel"
  assert_eq "" "$out"
}

test_case T1_3_postgres_dir_is_db_and_postgres T1_3_postgres_dir_is_db_and_postgres
test_case T1_4_sqlite_dir_is_db_not_postgres T1_4_sqlite_dir_is_db_not_postgres
test_case T1_5_empty_or_missing_dir_has_no_db_and_is_silent T1_5_empty_or_missing_dir_has_no_db_and_is_silent
test_case T1_6_pre_update_dbs_includes_postgres_dependency T1_6_pre_update_dbs_includes_postgres_dependency
test_case T1_7_pre_update_dbs_own_sqlite_only_and_ignores_plain_dependency T1_7_pre_update_dbs_own_sqlite_only_and_ignores_plain_dependency
tests_done
