#!/usr/bin/env bash
# Тесты раннера run.sh: каталог с заготовленными test-*.sh, запуск, код выхода и итог.
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=scripts/tests/helpers.sh
source "$HERE/helpers.sh"

# fixture_ok DIR - файл с проходящим кейсом.
fixture_ok() {
  cat >"$1/test-ok.sh" <<FIX
source "$HERE/helpers.sh"
case_ok() { assert_eq 1 1; }
test_case ok_case case_ok
tests_done
FIX
}

T1_1_failed_case_gives_exit_1() {
  setup
  local dir="$TMP/cases" out rc=0
  mkdir -p "$dir"
  fixture_ok "$dir"
  cat >"$dir/test-bad.sh" <<FIX
source "$HERE/helpers.sh"
case_bad() { assert_eq 1 2; }
test_case bad_case case_bad
tests_done
FIX
  out=$(bash "$HERE/run.sh" "$dir" 2>&1) || rc=$?
  assert_eq 1 "$rc" "код выхода раннера"
  assert_contains "$out" "bad_case"
  assert_contains "$out" "1 упал"
}

T1_2_all_green_gives_exit_0() {
  setup
  local dir="$TMP/cases" out rc=0
  mkdir -p "$dir"
  fixture_ok "$dir"
  out=$(bash "$HERE/run.sh" "$dir" 2>&1) || rc=$?
  assert_eq 0 "$rc" "код выхода раннера"
  assert_contains "$out" "1 прошло"
  assert_contains "$out" "0 упало"
}

test_case T1_1_failed_case_gives_exit_1 T1_1_failed_case_gives_exit_1
test_case T1_2_all_green_gives_exit_0 T1_2_all_green_gives_exit_0
tests_done
