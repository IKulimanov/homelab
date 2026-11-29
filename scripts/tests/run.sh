#!/usr/bin/env bash
# Раннер тестов bash: запускает каждый test-*.sh из каталога и печатает общий итог.
#   run.sh [КАТАЛОГ]  - по умолчанию каталог самого раннера
# Кейсы считаются по строкам "ok " и "FAIL " из вывода файла (их печатает test_case из helpers.sh).
set -uo pipefail

dir=${1:-$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)}
shopt -s nullglob
files=("$dir"/test-*.sh)
# Пустой или неверный каталог - ошибка: иначе опечатка в пути давала бы зелёный прогон.
if [[ ${#files[@]} -eq 0 ]]; then
  echo "в $dir нет файлов test-*.sh" >&2
  exit 1
fi

passed=0 failed=0 failed_names=()
for file in "${files[@]}"; do
  name=${file##*/}
  echo "== $name"
  rc=0
  out=$(bash "$file" 2>&1) || rc=$?
  [[ -z "$out" ]] || printf '%s\n' "$out"
  ok=$(grep -c '^ok ' <<<"$out")
  bad=$(grep -c '^FAIL ' <<<"$out")
  passed=$((passed + ok))
  failed=$((failed + bad))
  while read -r case_name; do
    [[ -z "$case_name" ]] || failed_names+=("$name: $case_name")
  done < <(sed -n 's/^FAIL //p' <<<"$out")
  # Файл завершился с ошибкой, но ни один кейс не упал: сбой вне кейсов (синтаксис, source, exit).
  if [[ $rc -ne 0 && $bad -eq 0 ]]; then
    failed=$((failed + 1))
    failed_names+=("$name: код $rc вне кейсов")
  fi
done

echo
echo "итого: $passed прошло, $failed упало"
[[ $failed -gt 0 ]] || exit 0
printf '  FAIL %s\n' "${failed_names[@]}"
exit 1
