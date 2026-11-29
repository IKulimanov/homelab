#!/usr/bin/env bash
# Тесты scripts/lib.sh.
# Тела заглушек пишутся в одинарных кавычках намеренно: переменные раскрывает сама заглушка при вызове.
# shellcheck disable=SC2016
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

# reader_secrets - miniflux.env из образца и пустой miniflux-db.env, как после install_service.
reader_secrets() {
  cp "$REPO_ROOT/env/miniflux.env.example" "$SECRETS_DIR/miniflux.env"
  : >"$SECRETS_DIR/miniflux-db.env"
}

T4_1_install_reader_generates_password_and_database_url() {
  load_lib
  reader_secrets
  install_reader
  local pw url
  pw=$(env_get POSTGRES_PASSWORD "$SECRETS_DIR/miniflux-db.env")
  [[ "$pw" =~ ^[0-9a-f]{48}$ ]] || _fail "пароль не 48 hex-символов: [$pw]"
  url=$(env_get DATABASE_URL "$SECRETS_DIR/miniflux.env")
  assert_eq "postgres://miniflux:$pw@miniflux-db/miniflux?sslmode=disable" "$url" "DATABASE_URL"
  assert_contains "$(<"$SECRETS_DIR/miniflux.env")" "Обязателен" "комментарии образца"
}

T4_2_install_reader_twice_keeps_password_and_url() {
  load_lib
  reader_secrets
  install_reader
  local pw1 url1 pw2 url2
  pw1=$(env_get POSTGRES_PASSWORD "$SECRETS_DIR/miniflux-db.env")
  url1=$(env_get DATABASE_URL "$SECRETS_DIR/miniflux.env")
  install_reader
  pw2=$(env_get POSTGRES_PASSWORD "$SECRETS_DIR/miniflux-db.env")
  url2=$(env_get DATABASE_URL "$SECRETS_DIR/miniflux.env")
  [[ -n "$pw1" ]] || _fail "после первого вызова пароль пуст"
  assert_eq "$pw1" "$pw2" "POSTGRES_PASSWORD"
  assert_eq "$url1" "$url2" "DATABASE_URL"
}

T4_3_install_reader_without_db_env_changes_nothing() {
  load_lib
  printf '# Обязателен.\nDATABASE_URL=\n' >"$SECRETS_DIR/miniflux.env"
  cp "$SECRETS_DIR/miniflux.env" "$TMP/before.env"
  local rc=0
  install_reader || rc=$?
  assert_eq 0 "$rc" "код"
  cmp "$TMP/before.env" "$SECRETS_DIR/miniflux.env" || _fail "miniflux.env изменился"
  assert_no_file "$SECRETS_DIR/miniflux-db.env"
}

T4_4_reader_examples_declare_required_keys() {
  load_lib
  local out
  out=$(required_keys "$REPO_ROOT/env/miniflux.env.example" | sort | tr -d '\r' | tr '\n' ' ')
  assert_eq "ADMIN_PASSWORD ADMIN_USERNAME DATABASE_URL " "$out" "miniflux"
  out=$(required_keys "$REPO_ROOT/env/miniflux-db.env.example" | tr -d '\r')
  assert_eq "POSTGRES_PASSWORD" "$out" "miniflux-db"
  assert_eq "" "$(env_get ADMIN_PASSWORD "$REPO_ROOT/env/miniflux.env.example")" "ADMIN_PASSWORD пуст"
}

T4_6_install_reader_dies_when_openssl_gives_nothing() {
  load_lib
  reader_secrets
  stub openssl 'exit 0'
  local rc=0
  ( install_reader ) >/dev/null 2>&1 || rc=$?
  [[ "$rc" -ne 0 ]] || _fail "код 0 при пустом выводе openssl"
  assert_eq "" "$(env_get POSTGRES_PASSWORD "$SECRETS_DIR/miniflux-db.env")" "POSTGRES_PASSWORD"
  assert_eq "" "$(env_get DATABASE_URL "$SECRETS_DIR/miniflux.env")" "DATABASE_URL"
}

# stub_install - install без root: каталоги и копия файла, -m, -o и -g не применяются.
stub_install() {
  stub install 'dir=0 args=()
while [ $# -gt 0 ]; do
  case "$1" in
    -d) dir=1 ;;
    -m | -o | -g) shift ;;
    *) args+=("$1") ;;
  esac
  shift
done
if [ "$dir" = 1 ]; then mkdir -p "${args[@]}"; else cp "${args[0]}" "${args[1]}"; fi'
}

T4_7_install_service_miniflux_then_db_fills_password_and_url() {
  load_lib
  stub_install
  # Порядок как в install.sh и update.sh: по алфавиту, miniflux раньше miniflux-db.
  install_service miniflux >/dev/null
  install_service miniflux-db >/dev/null
  local pw url
  pw=$(env_get POSTGRES_PASSWORD "$SECRETS_DIR/miniflux-db.env")
  [[ "$pw" =~ ^[0-9a-f]{48}$ ]] || _fail "пароль не 48 hex-символов: [$pw]"
  url=$(env_get DATABASE_URL "$SECRETS_DIR/miniflux.env")
  assert_eq "postgres://miniflux:$pw@miniflux-db/miniflux?sslmode=disable" "$url" "DATABASE_URL"
}

# letterfeed_secrets - letterfeed.env из образца, как после install_service.
letterfeed_secrets() {
  cp "$REPO_ROOT/env/letterfeed.env.example" "$SECRETS_DIR/letterfeed.env"
}

N1_install_letterfeed_generates_secret_key() {
  load_lib
  letterfeed_secrets
  install_letterfeed
  local key
  key=$(env_get LETTERFEED_SECRET_KEY "$SECRETS_DIR/letterfeed.env")
  [[ "$key" =~ ^[0-9a-f]{64}$ ]] || _fail "ключ не 64 hex-символа: [$key]"
  assert_contains "$(<"$SECRETS_DIR/letterfeed.env")" "Обязателен" "комментарии образца"
  assert_eq "" "$(env_get LETTERFEED_IMAP_PASSWORD "$SECRETS_DIR/letterfeed.env")" "пароль почты не тронут"
}

N2_install_letterfeed_twice_keeps_secret_key() {
  load_lib
  letterfeed_secrets
  install_letterfeed
  local key1 key2
  key1=$(env_get LETTERFEED_SECRET_KEY "$SECRETS_DIR/letterfeed.env")
  install_letterfeed
  key2=$(env_get LETTERFEED_SECRET_KEY "$SECRETS_DIR/letterfeed.env")
  [[ -n "$key1" ]] || _fail "после первого вызова ключ пуст"
  assert_eq "$key1" "$key2" "LETTERFEED_SECRET_KEY"
}

N3_install_letterfeed_dies_when_openssl_gives_nothing() {
  load_lib
  letterfeed_secrets
  stub openssl 'exit 0'
  local rc=0
  ( install_letterfeed ) >/dev/null 2>&1 || rc=$?
  [[ "$rc" -ne 0 ]] || _fail "код 0 при пустом выводе openssl"
  assert_eq "" "$(env_get LETTERFEED_SECRET_KEY "$SECRETS_DIR/letterfeed.env")" "LETTERFEED_SECRET_KEY"
}

N4_letterfeed_example_declares_required_keys() {
  load_lib
  local out key example="$REPO_ROOT/env/letterfeed.env.example"
  out=$(required_keys "$example" | sort | tr -d '\r' | tr '\n' ' ')
  assert_eq "LETTERFEED_AUTH_PASSWORD LETTERFEED_AUTH_USERNAME LETTERFEED_IMAP_PASSWORD LETTERFEED_IMAP_USERNAME LETTERFEED_SECRET_KEY " \
    "$out" "letterfeed"
  # Секреты в образце пусты: иначе сервис запустился бы с чужим значением из репозитория.
  for key in LETTERFEED_IMAP_USERNAME LETTERFEED_IMAP_PASSWORD LETTERFEED_AUTH_PASSWORD LETTERFEED_SECRET_KEY; do
    assert_eq "" "$(env_get "$key" "$example" | tr -d '\r')" "$key пуст"
  done
}

N5_install_service_letterfeed_fills_only_secret_key() {
  load_lib
  stub_install
  install_service letterfeed >/dev/null
  local key missing
  key=$(env_get LETTERFEED_SECRET_KEY "$SECRETS_DIR/letterfeed.env")
  [[ "$key" =~ ^[0-9a-f]{64}$ ]] || _fail "ключ не 64 hex-символа: [$key]"
  [[ -d "$SRV_DIR/letterfeed/data" ]] || _fail "нет каталога данных"
  # Ящик и пароли вписывает человек: до этого launch_new сервис не запускает.
  # missing_keys добавляет и пустые ключи общего homelab.env: здесь важны только ключи сервиса.
  missing=$(missing_keys letterfeed | grep '^LETTERFEED_' | sort | tr '\n' ' ')
  assert_eq "LETTERFEED_AUTH_PASSWORD LETTERFEED_IMAP_PASSWORD LETTERFEED_IMAP_USERNAME " "$missing" "пустые ключи"
}

T4_5_every_stack_dir_is_registered_and_reader_is_auto() {
  load_lib
  local dir name entry found reader=""
  for dir in "$REPO_ROOT"/stacks/*/; do
    name=$(basename "$dir")
    found=""
    for entry in "${STACKS[@]}"; do
      [[ "${entry%% *}" == "$name" ]] && found=$entry
    done
    [[ -n "$found" ]] || _fail "stacks/$name нет в STACKS"
  done
  for entry in "${STACKS[@]}"; do
    [[ "${entry%% *}" == reader ]] && reader=$entry
  done
  assert_eq "reader auto $HOMELAB_ENV" "$reader" "строка reader"
}

# stub_notify - notify подменяется после source: lib.sh задаёт свой. Вызов N пишет $TMP/notify/N.txt и N.event.
stub_notify() {
  mkdir -p "$TMP/notify"
  notify() {
    local n
    n=$(find "$TMP/notify" -name '*.txt' | wc -l | tr -d ' ')
    n=$((n + 1))
    printf '%s\n' "$1" >"$TMP/notify/$n.txt"
    printf '%s' "${2:-}" >"$TMP/notify/$n.event"
  }
}

notify_count() { find "$TMP/notify" -name '*.txt' | wc -l | tr -d ' '; }

# stub_curl_args - curl пишет в $CURL_LOG свои аргументы (ARG ...) и содержимое файлов "@путь" (HDR ...).
stub_curl_args() {
  export CURL_LOG="$TMP/curl.log"
  stub curl 'for a in "$@"; do
  printf "ARG %s\n" "$a" >>"$CURL_LOG"
  case "$a" in @*) printf "HDR %s\n" "$(cat "${a#@}")" >>"$CURL_LOG" ;; esac
done
echo "[]"'
}

T8_1_fail_once_notifies_once_and_logs_every_time() {
  load_lib
  stub_notify
  local out
  out=$( { fail_once k "сбой"; fail_once k "сбой"; } 2>&1 )
  assert_eq 1 "$(notify_count)" "вызовов notify"
  assert_eq "сбой" "$(cat "$TMP/notify/1.txt")" "текст"
  assert_eq 2 "$(grep -c 'ошибка: сбой' <<<"$out")" "строк в журнале"
  assert_file "$STATE_DIR/failed-k"
}

T8_2_clear_fail_notifies_once_and_removes_flag() {
  load_lib
  stub_notify
  touch "$STATE_DIR/failed-k"
  clear_fail k "снова работает"
  clear_fail k "снова работает"
  assert_eq 1 "$(notify_count)" "вызовов notify"
  assert_eq "снова работает" "$(cat "$TMP/notify/1.txt")" "текст"
  assert_no_file "$STATE_DIR/failed-k"
}

T8_3_miniflux_get_without_key_returns_2_reminds_once_and_skips_curl() {
  load_lib
  stub_notify
  stub_curl_args
  printf 'ADMIN_USERNAME=admin\n' >"$SECRETS_DIR/miniflux.env"
  local rc1=0 rc2=0 out1 out2
  out1=$(miniflux_get /v1/feeds 2>&1) || rc1=$?
  out2=$(miniflux_get /v1/feeds 2>&1) || rc2=$?
  assert_eq 2 "$rc1" "код первого вызова"
  assert_eq 2 "$rc2" "код второго вызова"
  assert_contains "$out1" "MINIFLUX_API_KEY" "журнал"
  assert_contains "$out2" "MINIFLUX_API_KEY" "журнал"
  assert_eq 1 "$(notify_count)" "вызовов notify"
  assert_contains "$(cat "$TMP/notify/1.txt")" "MINIFLUX_API_KEY"
  assert_file "$STATE_DIR/failed-miniflux-key"
  assert_no_file "$CURL_LOG"
}

T8_4_miniflux_get_sends_key_in_header_file_not_in_arguments() {
  load_lib
  stub_notify
  stub_curl_args
  printf 'MINIFLUX_API_KEY=k123\n' >"$SECRETS_DIR/miniflux.env"
  printf 'LAN_IP=10.0.0.5\n' >>"$HOMELAB_ENV"
  export LAN_IP=10.0.0.5
  miniflux_get /v1/feeds >/dev/null
  local calls args
  calls=$(cat "$CURL_LOG")
  args=$(grep '^ARG ' "$CURL_LOG")
  assert_contains "$calls" "ARG http://10.0.0.5:8070/v1/feeds" "адрес"
  assert_contains "$calls" "HDR X-Auth-Token: k123" "заголовок"
  [[ "$args" != *k123* ]] || _fail "ключ виден в аргументах curl: $args"
  assert_eq 0 "$(notify_count)" "вызовов notify"
}

T8_5_miniflux_get_with_key_clears_reminder_flag_and_calls_curl() {
  load_lib
  stub_notify
  stub_curl_args
  printf 'MINIFLUX_API_KEY=k123\n' >"$SECRETS_DIR/miniflux.env"
  touch "$STATE_DIR/failed-miniflux-key"
  miniflux_get /v1/feeds >/dev/null
  assert_no_file "$STATE_DIR/failed-miniflux-key"
  assert_eq 1 "$(notify_count)" "вызовов notify"
  assert_contains "$(cat "$TMP/notify/1.txt")" "MINIFLUX_API_KEY задан"
  assert_file "$CURL_LOG"
}

# stub_git_branch - git отвечает на symbolic-ref именем ветки из файла; пустой файл - HEAD без ветки.
# Путь к файлу передаётся заглушке экспортированной переменной: TMP из setup в окружение не попадает.
stub_git_branch() {
  export GIT_BRANCH_FILE="$TMP/branch"
  printf '%s' "$1" >"$GIT_BRANCH_FILE"
  stub git 'b=$(cat "$GIT_BRANCH_FILE"); [ -n "$b" ] || exit 1; echo "$b"'
}

D1_deploy_from_main_is_allowed_silently() {
  load_lib
  stub_notify
  stub_git_branch main
  local rc=0
  deploy_branch_ok || rc=$?
  assert_eq 0 "$rc" "код на main"
  assert_eq 0 "$(notify_count)" "вызовов notify"
}

D2_deploy_from_other_branch_is_refused_and_notified_once() {
  load_lib
  stub_notify
  stub_git_branch feat/x
  local rc=0
  deploy_branch_ok || rc=$?
  assert_eq 1 "$rc" "код на чужой ветке"
  rc=0
  deploy_branch_ok || rc=$?
  assert_eq 1 "$rc" "код при повторе"
  assert_eq 1 "$(notify_count)" "вызовов notify"
  assert_contains "$(cat "$TMP/notify/1.txt")" "feat/x"
  assert_contains "$(cat "$TMP/notify/1.txt")" "main"
}

D3_detached_head_is_refused() {
  load_lib
  stub_notify
  stub_git_branch ""
  local rc=0
  deploy_branch_ok || rc=$?
  assert_eq 1 "$rc" "код без ветки"
  assert_eq 1 "$(notify_count)" "вызовов notify"
}

D4_back_on_main_reports_recovery_once() {
  load_lib
  stub_notify
  stub_git_branch feat/x
  deploy_branch_ok || true
  stub_git_branch main
  local rc=0
  deploy_branch_ok || rc=$?
  deploy_branch_ok || rc=$?
  assert_eq 0 "$rc" "код после возврата на main"
  assert_eq 2 "$(notify_count)" "вызовов notify: отказ и восстановление"
}

D5_update_sh_checks_branch_before_git_pull() {
  load_lib
  local check pull
  check=$(grep -n 'deploy_branch_ok' "$REPO_ROOT/scripts/update.sh" | head -1 | cut -d: -f1)
  pull=$(grep -n 'pull --ff-only' "$REPO_ROOT/scripts/update.sh" | head -1 | cut -d: -f1)
  [[ -n "$check" ]] || _fail "update.sh не вызывает deploy_branch_ok"
  [[ "$check" -lt "$pull" ]] || _fail "проверка ветки стоит после git pull: $check >= $pull"
}

test_case T1_3_postgres_dir_is_db_and_postgres T1_3_postgres_dir_is_db_and_postgres
test_case T1_4_sqlite_dir_is_db_not_postgres T1_4_sqlite_dir_is_db_not_postgres
test_case T1_5_empty_or_missing_dir_has_no_db_and_is_silent T1_5_empty_or_missing_dir_has_no_db_and_is_silent
test_case T1_6_pre_update_dbs_includes_postgres_dependency T1_6_pre_update_dbs_includes_postgres_dependency
test_case T1_7_pre_update_dbs_own_sqlite_only_and_ignores_plain_dependency T1_7_pre_update_dbs_own_sqlite_only_and_ignores_plain_dependency
test_case T4_1_install_reader_generates_password_and_database_url T4_1_install_reader_generates_password_and_database_url
test_case T4_2_install_reader_twice_keeps_password_and_url T4_2_install_reader_twice_keeps_password_and_url
test_case T4_3_install_reader_without_db_env_changes_nothing T4_3_install_reader_without_db_env_changes_nothing
test_case T4_4_reader_examples_declare_required_keys T4_4_reader_examples_declare_required_keys
test_case T4_5_every_stack_dir_is_registered_and_reader_is_auto T4_5_every_stack_dir_is_registered_and_reader_is_auto
test_case T4_6_install_reader_dies_when_openssl_gives_nothing T4_6_install_reader_dies_when_openssl_gives_nothing
test_case T4_7_install_service_miniflux_then_db_fills_password_and_url T4_7_install_service_miniflux_then_db_fills_password_and_url
test_case N1_install_letterfeed_generates_secret_key N1_install_letterfeed_generates_secret_key
test_case N2_install_letterfeed_twice_keeps_secret_key N2_install_letterfeed_twice_keeps_secret_key
test_case N3_install_letterfeed_dies_when_openssl_gives_nothing N3_install_letterfeed_dies_when_openssl_gives_nothing
test_case N4_letterfeed_example_declares_required_keys N4_letterfeed_example_declares_required_keys
test_case N5_install_service_letterfeed_fills_only_secret_key N5_install_service_letterfeed_fills_only_secret_key
test_case T8_1_fail_once_notifies_once_and_logs_every_time T8_1_fail_once_notifies_once_and_logs_every_time
test_case T8_2_clear_fail_notifies_once_and_removes_flag T8_2_clear_fail_notifies_once_and_removes_flag
test_case T8_3_miniflux_get_without_key_returns_2_reminds_once_and_skips_curl T8_3_miniflux_get_without_key_returns_2_reminds_once_and_skips_curl
test_case T8_4_miniflux_get_sends_key_in_header_file_not_in_arguments T8_4_miniflux_get_sends_key_in_header_file_not_in_arguments
test_case T8_5_miniflux_get_with_key_clears_reminder_flag_and_calls_curl T8_5_miniflux_get_with_key_clears_reminder_flag_and_calls_curl
test_case D1_deploy_from_main_is_allowed_silently D1_deploy_from_main_is_allowed_silently
test_case D2_deploy_from_other_branch_is_refused_and_notified_once D2_deploy_from_other_branch_is_refused_and_notified_once
test_case D3_detached_head_is_refused D3_detached_head_is_refused
test_case D4_back_on_main_reports_recovery_once D4_back_on_main_reports_recovery_once
test_case D5_update_sh_checks_branch_before_git_pull D5_update_sh_checks_branch_before_git_pull
tests_done
