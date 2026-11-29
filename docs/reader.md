# Читалка RSS: Miniflux

Miniflux - читалка RSS в стеке `reader`, файл `stacks/reader/compose.yaml`. Веб-интерфейс и API -
`http://<LAN_IP>:8070`, только из домашней сети; без `LAN_IP` порт слушает только сервер, открыть можно через
`ssh -L 8070:localhost:8070 <сервер>`. Стек внешний: образы чужие, версии закреплены в compose
(`miniflux/miniflux:2.3.5`, `postgres:18`), отката по тегу в панели нет. Обновляется кнопкой "Обновить сейчас" вместе с `platform` и `apps`.

| Контейнер | Что | Секреты | Данные |
|---|---|---|---|
| `miniflux` | читалка, мигрирует схему базы при старте | `/srv/secrets/miniflux.env`: `ADMIN_USERNAME`, `ADMIN_PASSWORD`, `DATABASE_URL`, `MINIFLUX_API_KEY` | нет |
| `miniflux-db` | PostgreSQL 18 | `/srv/secrets/miniflux-db.env`: `POSTGRES_PASSWORD` | `/srv/miniflux-db/data` |

По расписанию, время Бишкека:

| Когда | Что | Куда |
|---|---|---|
| каждый день в 3:30 и перед обновлением `miniflux` или `miniflux-db` | дамп базы, `backup.sh` | `/mnt/backup/miniflux-db/`, 30 дней |
| воскресенье, 4:00 | список фидов в OPML, `export-opml.sh` | `/mnt/backup/miniflux/feeds-ГГГГ-ММ-ДД.opml`, 30 дней |
| воскресенье, 11:00 | отчёт о фидах, `check-feeds.sh` | служебный бот |

## Установка

1. Забрать репозиторий на сервер:

   ```bash
   sudo git -C /opt/homelab pull
   ```

2. Дописать `reader` в строку `PANEL_PROJECTS` в `/srv/secrets/panel.env`:

   ```
   PANEL_PROJECTS=platform,apps,media-stack,reader
   ```

   Строка в файле перекрывает значение по умолчанию: без правки "Экипаж" стек `reader` не покажет.
3. Включить новые таймеры:

   ```bash
   sudo /opt/homelab/scripts/install.sh
   ```

   `git pull` обновляет только файлы юнитов в `/opt/homelab/systemd`. В `/etc/systemd/system` их копирует и
   включает `install.sh`: без повторного запуска не будет ни копии OPML, ни отчёта о фидах. То же после любого
   `git pull`, который принёс новый таймер.
4. Нажать "Обновить сейчас" в панели или `/update` в боте. `update.sh` создаёт `/srv/miniflux-db/data` и файлы
   секретов из образцов, генерирует пароль базы в `POSTGRES_PASSWORD` и `DATABASE_URL` и запускает
   `miniflux-db`. `miniflux` ждёт `ADMIN_PASSWORD`: приходит сообщение "Приехал новый сервис miniflux".
5. В Сейфе панели, файл `miniflux.env`: вписать `ADMIN_PASSWORD` (не короче 6 символов), "Сохранить и применить".
   `miniflux` запустится и создаст пользователя `admin`. Дальше пароль меняется в настройках Miniflux:
   `ADMIN_PASSWORD` читается только при создании пользователя.
6. Проверить: открыть `http://<LAN_IP>:8070` и войти как `admin`. На сервере:

   ```bash
   docker ps --filter label=com.docker.compose.project=reader
   docker inspect -f '{{.Name}} {{.State.Health.Status}}' miniflux-db miniflux
   systemctl list-timers 'homelab-*'
   ```

   Оба контейнера `healthy`, в списке таймеров есть `homelab-check-feeds.timer` и `homelab-export-opml.timer`.

## Если miniflux-db не поднялся

PostgreSQL работает от пользователя 65532 (`user: "65532:65532"` в compose). Каталог `/srv/miniflux-db/data`
создаёт `update.sh` с этим владельцем и правами `0700`. На живом сервере такой запуск ещё не проверялся, поэтому
при первой установке лог базы смотреть в любом случае:

```bash
docker logs miniflux-db
sudo ls -ln /srv/miniflux-db
```

- **`Permission denied` на `/var/lib/postgresql`.** Владелец каталога не 65532:
  `sudo chown -R 65532:65532 /srv/miniflux-db/data`, затем `docker restart miniflux-db`.
- **initdb не находит пользователя**, например `could not look up effective user ID 65532`. Запасной путь: убрать
  `user:` у `miniflux-db` в `stacks/reader/compose.yaml`, а каталог данных отдавать `999:999` (пользователь
  `postgres` в образе) в `install_reader` в `scripts/lib.sh`. Это правка репозитория через git, отдельной задачей;
  compose на сервере руками не править.

## Импорт фидов из OPML

Стартовый список фидов - [reader/feeds.opml](reader/feeds.opml): 21 фид в 7 папках. Все источники с типом и
папкой - в [reader/sources.md](reader/sources.md), правила фильтрации - в [reader/rules.md](reader/rules.md).
Файл [reader/feeds-rsshub.opml](reader/feeds-rsshub.opml) импортируется только после установки RSSHub: адреса в
нём ведут на `http://rsshub:1200`. Запасной выход - [переезд на Feedbin](reader/migration-feedbin.md).

Импорт - в браузере: страница
`http://<LAN_IP>:8070/import`, выбрать файл и импортировать. Так же возвращается список фидов из недельной копии
`/mnt/backup/miniflux/feeds-ГГГГ-ММ-ДД.opml`, если база потеряна, а дампа нет.

## API-ключ и отчёт о фидах

`check-feeds.sh` и `export-opml.sh` ходят в API Miniflux с ключом `MINIFLUX_API_KEY`.

1. В Miniflux: Settings -> API Keys (`http://<LAN_IP>:8070/keys`), создать ключ.
2. В Сейфе панели, файл `miniflux.env`: вписать `MINIFLUX_API_KEY`, "Сохранить и применить". `miniflux`
   пересоздаётся, читалка недоступна несколько секунд.
3. Проверить сразу, не дожидаясь воскресенья:

   ```bash
   sudo systemctl start homelab-check-feeds.service homelab-export-opml.service
   journalctl -u homelab-check-feeds -u homelab-export-opml -n 30
   ```

Без ключа оба скрипта присылают в служебный бот одно напоминание "MINIFLUX_API_KEY не задан" на двоих, дальше
молчат и завершаются без ошибки. Флаг напоминания - `/var/lib/homelab/failed-miniflux-key`. Когда ключ появился,
приходит "MINIFLUX_API_KEY задан".

Отчёт приходит по воскресеньям в 11:00. Первая строка - "Фиды Miniflux: все K в порядке" или "Фиды Miniflux:
N с ошибками, M молчат (всего K)", K - число включённых фидов. Отключённые фиды не проверяются. Дальше по строке
на фид, сначала ошибки:

| Строка | Значит |
|---|---|
| `<название>: <сообщение>` | Miniflux не смог разобрать фид, сообщение - его ошибка |
| `<название>: <дней> дн без записей` | последняя запись старше 30 дней; у фидов с `/telegram/` в адресе - старше 3 дней |
| `<название>: нет записей` | у фида нет ни одной записи |
| `<название>: не удалось проверить` | Miniflux не отдал записи этого фида; остальные фиды проверены |

В сообщении не больше 30 фидов и не больше 4000 символов (лимит Telegram - 4096), остальные - строкой
"...и ещё N". Пороги - `SILENT_DAYS`, `SILENT_DAYS_TELEGRAM` и `REPORT_LINES` в `scripts/check-feeds.sh`.

Вместо отчёта может прийти одно из двух сообщений:
- "Miniflux не ответил, отчёт не собран" - контейнер не работает или порт недоступен;
- "Miniflux отклонил MINIFLUX_API_KEY - ключ неверный или отозван" - создать новый ключ в Miniflux и сохранить
  его в Сейфе панели.

Копия OPML не попадает в "Морозильник". Если она не сделалась (диск копий не подключён, Miniflux не ответил или
отклонил ключ, вместо OPML пришла другая страница), приходит "OPML Miniflux не сохранён" с причиной.

## Копия базы и восстановление

`backup.sh` снимает `pg_dump` через `docker exec miniflux-db`: каждый день в 3:30 и перед обновлением `miniflux`
или `miniflux-db`. Схему мигрирует `miniflux` при старте, поэтому его обновление тоже даёт копию базы. Имена
файлов и проверка дампа - в [backup-restore.md](backup-restore.md#postgresql).

Дамп - обычный SQL без удаления таблиц, поэтому он восстанавливается в пустую базу. Восстановление:

```bash
sudo ls -lt /mnt/backup/miniflux-db/ | head
sudo /opt/homelab/scripts/backup.sh miniflux-db manual
docker stop miniflux
docker exec miniflux-db sh -c 'dropdb -U "$POSTGRES_USER" --force "$POSTGRES_DB" &&
  createdb -U "$POSTGRES_USER" "$POSTGRES_DB"'
sudo gunzip -c /mnt/backup/miniflux-db/miniflux-db-2026-12-01.sql.gz |
  docker exec -i miniflux-db sh -c 'psql -v ON_ERROR_STOP=1 -q -U "$POSTGRES_USER" -d "$POSTGRES_DB"'
docker start miniflux
docker logs -f miniflux
```

Вторая команда сохраняет текущую базу перед удалением, как `.broken` у SQLite. `ON_ERROR_STOP=1` останавливает
`psql` на первой ошибке с ненулевым кодом: база восстановлена не целиком, команды `dropdb`, `createdb` и `psql`
повторить с другим файлом. `docker start miniflux` обязателен: остановленный руками сервис обновление не запускает.

Если вместе с базой откатывается версия Miniflux: вернуть прежний тег в `stacks/reader/compose.yaml` через git,
"Обновить сейчас", затем восстановить копию `pre-update`.

## Пароль базы

`POSTGRES_PASSWORD` PostgreSQL читает только при первом запуске, когда создаёт кластер в пустом каталоге. Правка
этого ключа в Сейфе пароль не меняет, а правка `DATABASE_URL` без смены пароля в базе отключит Miniflux от базы.
Смена пароля:

1. Новый пароль: `openssl rand -hex 24`. Шестнадцатеричный пароль вставляется в адрес без экранирования.
2. Сменить его в базе, `psql` спросит пароль дважды:

   ```bash
   docker exec -it miniflux-db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "\password miniflux"'
   ```

3. В Сейфе, файл `miniflux.env`: `DATABASE_URL=postgres://miniflux:<пароль>@miniflux-db/miniflux?sslmode=disable`.
   В `miniflux-db.env` - тот же пароль в `POSTGRES_PASSWORD`, чтобы файлы не расходились. "Сохранить и применить"
   пересоздаёт оба контейнера.

## Новая версия

Новая версия Miniflux - правка тега в `stacks/reader/compose.yaml`, push в `main` и "Обновить сейчас". Перед
пересозданием `miniflux` `update.sh` снимает копию `pre-update` базы.

Тег `postgres:18` так не меняется: `postgres:19` создаст рядом пустой кластер в `/srv/miniflux-db/data/19`,
и Miniflux начнёт с пустой базы. Переход на новую основную версию PostgreSQL - через дамп и восстановление,
отдельной задачей.
