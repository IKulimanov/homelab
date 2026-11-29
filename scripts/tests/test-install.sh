#!/usr/bin/env bash
# Тесты состава systemd-юнитов и scripts/install.sh: ни один таймер не остаётся невключённым.
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=scripts/tests/helpers.sh
source "$HERE/helpers.sh"

REPO_ROOT=$(cd "$HERE/../.." && pwd)

T9_5_install_enables_every_timer() {
  local line timer name
  line=$(grep 'systemctl enable --now' "$REPO_ROOT/scripts/install.sh")
  assert_file "$REPO_ROOT/systemd/homelab-check-feeds.timer"
  assert_file "$REPO_ROOT/systemd/homelab-export-opml.timer"
  for timer in "$REPO_ROOT"/systemd/*.timer; do
    name=$(basename "$timer")
    assert_contains "$line" "$name" "таймер не включается в install.sh"
  done
}

T9_6_every_timer_has_service_with_executable_script_and_bishkek_schedule() {
  local timer name unit exec_path script mode
  assert_file "$REPO_ROOT/systemd/homelab-check-feeds.timer"
  assert_file "$REPO_ROOT/systemd/homelab-export-opml.timer"
  for timer in "$REPO_ROOT"/systemd/*.timer; do
    name=$(basename "$timer" .timer)
    unit="$REPO_ROOT/systemd/$name.service"
    assert_file "$unit"
    assert_contains "$(grep '^OnCalendar=' "$timer")" "Asia/Bishkek" "$name: OnCalendar"
    assert_contains "$(cat "$timer")" "Persistent=true" "$name"
    exec_path=$(sed -n 's/^ExecStart=\([^ ]*\).*/\1/p' "$unit" | tr -d '\r')
    assert_contains "$exec_path" "/opt/homelab/scripts/" "$name: ExecStart"
    script="scripts/${exec_path##*/}"
    assert_file "$REPO_ROOT/$script"
    # В CI права файла берутся из индекса git, поэтому проверяется режим там, а не только локальный -x.
    mode=$(git -C "$REPO_ROOT" ls-files -s -- "$script" | cut -d' ' -f1)
    assert_eq 100755 "$mode" "$name: режим $script в git"
  done
}

test_case T9_5_install_enables_every_timer T9_5_install_enables_every_timer
test_case T9_6_every_timer_has_service_with_executable_script_and_bishkek_schedule T9_6_every_timer_has_service_with_executable_script_and_bishkek_schedule
tests_done
