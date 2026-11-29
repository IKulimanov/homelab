# Читалка RSS: Miniflux

Miniflux - читалка RSS в стеке `reader`, файл `stacks/reader/compose.yaml`. Веб-интерфейс и API -
`http://<LAN_IP>:8070`, только из домашней сети; без `LAN_IP` порт слушает только сервер, открыть можно через
`ssh -L 8070:localhost:8070 <сервер>`. Стек внешний: образы чужие, версии закреплены в compose
(`miniflux/miniflux:2.3.5`, `postgres:18`, `diygod/rsshub:2026-11-28`, `redis:8.12.0-alpine`,
`letterfeed-backend:0.5.3`, `letterfeed-frontend:0.5.3`), отката по тегу в панели нет. Обновляется кнопкой
"Обновить сейчас" вместе с `platform` и `apps`.

| Контейнер | Что | Секреты | Данные |
|---|---|---|---|
| `miniflux` | читалка, мигрирует схему базы при старте | `/srv/secrets/miniflux.env`: `ADMIN_USERNAME`, `ADMIN_PASSWORD`, `DATABASE_URL`, `MINIFLUX_API_KEY` | нет |
| `miniflux-db` | PostgreSQL 18 | `/srv/secrets/miniflux-db.env`: `POSTGRES_PASSWORD` | `/srv/miniflux-db/data` |
| `rsshub` | фиды из Telegram-каналов и сайтов без RSS, [подробно](#rsshub) | нет | нет |
| `rsshub-redis` | кэш `rsshub` в памяти | нет | нет |
| `letterfeed` | рассылки из ящика Gmail в фиды, [подробно](#рассылки) | `/srv/secrets/letterfeed.env`: `LETTERFEED_IMAP_USERNAME`, `LETTERFEED_IMAP_PASSWORD`, `LETTERFEED_AUTH_USERNAME`, `LETTERFEED_AUTH_PASSWORD`, `LETTERFEED_SECRET_KEY` | `/srv/letterfeed/data` |
| `letterfeed-ui` | веб-интерфейс `letterfeed`, `http://<LAN_IP>:8072` | нет | нет |

По расписанию, время Бишкека:

| Когда | Что | Куда |
|---|---|---|
| каждый день в 3:30 и перед обновлением `miniflux` или `miniflux-db` | дамп базы, `backup.sh` | `/mnt/backup/miniflux-db/`, 30 дней |
| каждый день в 3:30 и перед обновлением `letterfeed` | копия `letterfeed.db`, `backup.sh` | `/mnt/backup/letterfeed/`, 30 дней |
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
Файл [reader/feeds-rsshub.opml](reader/feeds-rsshub.opml) импортируется только после
[установки RSSHub](#установка-rsshub): адреса в нём ведут на `http://rsshub:1200`. Запасной выход -
[переезд на Feedbin](reader/migration-feedbin.md).

Импорт - в браузере: страница
`http://<LAN_IP>:8070/import`, выбрать файл и импортировать. Так же возвращается список фидов из недельной копии
`/mnt/backup/miniflux/feeds-ГГГГ-ММ-ДД.opml`, если база потеряна, а дампа нет.

## RSSHub

RSSHub делает фиды из сайтов без RSS: сейчас это 4 Telegram-канала и Anthropic News. Miniflux забирает их по
адресу `http://rsshub:1200` в сети Docker `homelab`. Порт 1200 наружу не опубликован: у RSSHub нет входа по
паролю. Секретов и данных на диске у `rsshub` и `rsshub-redis` нет, в копии они не попадают.

| Настройка | Значение | Где |
|---|---|---|
| кэш | Redis в памяти, до 128 МБ, без записи на диск; после перезапуска пуст | `command` у `rsshub-redis` в compose |
| срок кэша | фид - 5 минут, текст записи - 1 час | умолчания RSSHub: `CACHE_EXPIRE`, `CACHE_CONTENT_EXPIRE` |
| доступ Miniflux к `rsshub` | `FETCHER_ALLOW_PRIVATE_NETWORKS=1` | `environment` у `miniflux` в compose |

`FETCHER_ALLOW_PRIVATE_NETWORKS=1` разрешает Miniflux забирать фиды с любого частного адреса, в том числе из
домашней сети. Без неё Miniflux 2.3.5 отказывает адресу `rsshub`. Пользователь у читалки один, поэтому это принято.

### Установка RSSHub

1. Нажать "Обновить сейчас" в панели или `/update` в боте. Секреты заполнять не нужно. За один прогон `update.sh`:
   - снимает копию `pre-update` базы и пересоздаёт `miniflux` с новой переменной, читалка недоступна несколько
     секунд;
   - ставит `rsshub`, через 30 секунд `rsshub-redis`.

   Приходят три сообщения: "Обновил сервисы (reader)", "Установил новый сервис rsshub" и "Установил новый сервис
   rsshub-redis".
2. Проверить на сервере:

   ```bash
   docker inspect -f '{{.Name}} {{.State.Health.Status}}' rsshub-redis rsshub miniflux
   docker logs rsshub 2>&1 | grep -i redis | tail -n 5
   docker exec rsshub curl -fsS http://localhost:1200/telegram/channel/addmeto | head -c 300
   docker exec rsshub curl -fsS http://localhost:1200/anthropic/news | head -c 300
   ```

   Все три контейнера `healthy`. Последняя строка про Redis в логе - `Redis connected.`: строки `Redis error` до
   неё остались от первых 30 секунд, когда `rsshub-redis` ещё не был запущен. Обе команды `curl` печатают начало
   XML с `<rss`.
3. Импортировать [reader/feeds-rsshub.opml](reader/feeds-rsshub.opml) на странице `http://<LAN_IP>:8070/import`:
   5 фидов в папках "1. AI" и "8. Central Asia / Telecom". Файл взять из клона репозитория на своей машине.
4. Открыть `http://<LAN_IP>:8070/feeds`: у пяти новых фидов есть записи и нет ошибок.

### Если фид RSSHub с ошибкой

Текст ошибки Miniflux показывает на странице фидов.

| Ошибка | Причина | Что делать |
|---|---|---|
| Miniflux не открывает адрес, в тексте есть `private network` | у `miniflux` нет `FETCHER_ALLOW_PRIVATE_NETWORKS` | "Обновить сейчас"; проверить: `docker exec miniflux env` |
| `no such host` или `connection refused` | `rsshub` не запущен | `docker ps -a --filter name=rsshub`, `docker logs --tail 50 rsshub` |
| код 503 от RSSHub | источник не ответил или сайт сменил вёрстку | `docker logs --tail 50 rsshub`; не прошло за сутки - [новая версия](#новая-версия) RSSHub |
| фид Telegram пустой | у канала закрыт просмотр в браузере: RSSHub читает `https://t.me/s/<имя>` | открыть эту страницу; записей нет и там - канал через RSSHub не забрать |

Отчёт `check-feeds.sh` считает фид с `/telegram/` в адресе молчащим через 3 дня без записей.

### Новый фид через RSSHub

Telegram-канал добавляется в Miniflux адресом `http://rsshub:1200/telegram/channel/<имя>`, имя - из ссылки
`t.me/<имя>`. Маршруты для других сайтов - в [списке маршрутов RSSHub](https://docs.rsshub.app/routes/). Новый
фид дописать в [reader/feeds-rsshub.opml](reader/feeds-rsshub.opml) и [reader/sources.md](reader/sources.md).

## Рассылки

Рассылки без RSS приходят письмами на отдельный ящик Gmail. LetterFeed (`letterfeed`) раз в 15 минут читает ящик
по IMAP и отдаёт каждую рассылку фидом Atom, Miniflux забирает фид по адресу `http://letterfeed:8000/feeds/<slug>`
в сети Docker `homelab`. Сервер только ходит наружу: к `imap.gmail.com:993`. Рассылок три: Software Lead Weekly,
еженедельная Benedict Evans и Money Stuff.

| Настройка | Значение | Где |
|---|---|---|
| ящик и пароль приложения | `LETTERFEED_IMAP_USERNAME`, `LETTERFEED_IMAP_PASSWORD` | Сейф, файл `letterfeed.env` |
| вход в интерфейс `http://<LAN_IP>:8072` | `LETTERFEED_AUTH_USERNAME` (`admin`), `LETTERFEED_AUTH_PASSWORD` | Сейф, файл `letterfeed.env` |
| ключ подписи сессий | `LETTERFEED_SECRET_KEY`, пишет `install_letterfeed` в `scripts/lib.sh` | Сейф, руками не править |
| сервер, папка, интервал опроса | `imap.gmail.com`, `INBOX`, 15 минут | `environment` у `letterfeed` в compose |
| база | `/srv/letterfeed/data/letterfeed.db`: рассылки, письма | копия - `backup.sh`, как у своих сервисов |

Ограничения LetterFeed 0.5.3:

- Фиды отдаются без пароля, даже когда вход в интерфейс включён. Поэтому порт 8000 наружу не опубликован.
- Мост берёт только непрочитанные письма. Письмо, открытое в Gmail раньше опроса, в фид не попадёт: ящик руками
  не читать, а открытое письмо пометить непрочитанным.
- Рассылка узнаётся по точному адресу отправителя из поля "От". Сменился адрес - дописать его рассылке в интерфейсе.
- Ящик один на весь LetterFeed.
- Проверка сертификата TLS у `imap.gmail.com` запуском не подтверждена (в LetterFeed открыт
  [PR #37](https://github.com/LeonMusCoden/LetterFeed/pull/37)). Это ещё одна причина держать для рассылок
  отдельный ящик без личной почты.

### Ящик Gmail

1. Завести новый аккаунт Google только для рассылок: [accounts.google.com/signup](https://accounts.google.com/signup).
   Пароль от него на сервер не попадает.
2. Включить двухэтапную аутентификацию: [myaccount.google.com/security](https://myaccount.google.com/security).
   Без неё Google не выдаёт пароли приложений.
3. Создать пароль приложения: [myaccount.google.com/apppasswords](https://myaccount.google.com/apppasswords), имя
   `letterfeed`. Google показывает 16 букв один раз, четырьмя группами через пробел: в Сейф они идут без пробелов.
4. В Gmail: Настройки -> "Пересылка и POP/IMAP". Если там есть переключатель "Включить IMAP", включить его.
5. Подписать ящик на рассылки и подтвердить подписку ссылкой из письма:
   - Software Lead Weekly - [softwareleadweekly.com](https://softwareleadweekly.com/);
   - Benedict Evans - [ben-evans.com/newsletter](https://www.ben-evans.com/newsletter);
   - Money Stuff - [bloomberg.com/account/newsletters](https://www.bloomberg.com/account/newsletters), нужен
     бесплатный аккаунт Bloomberg на этот же ящик.

### Установка LetterFeed

1. Нажать "Обновить сейчас" в панели или `/update` в боте. `update.sh` создаёт `/srv/letterfeed/data` и
   `/srv/secrets/letterfeed.env` из образца, генерирует `LETTERFEED_SECRET_KEY` и запускает `letterfeed-ui`.
   `letterfeed` ждёт секретов: приходят "Установил новый сервис letterfeed-ui" и "Приехал новый сервис letterfeed".
2. В Сейфе панели, файл `letterfeed.env`: вписать `LETTERFEED_IMAP_USERNAME` (адрес ящика целиком),
   `LETTERFEED_IMAP_PASSWORD` (пароль приложения без пробелов) и `LETTERFEED_AUTH_PASSWORD` (новый пароль для
   входа в интерфейс), "Сохранить и применить". Приходит "Установил новый сервис letterfeed".
3. Проверить на сервере:

   ```bash
   docker inspect -f '{{.Name}} {{.State.Health.Status}}' letterfeed letterfeed-ui
   docker logs --tail 30 letterfeed
   sudo ls -ln /srv/letterfeed/data
   ```

   Оба контейнера `healthy`, в логе нет ошибок входа IMAP, в каталоге данных лежит `letterfeed.db`.
4. Открыть `http://<LAN_IP>:8072` и войти как `admin` с паролем из `LETTERFEED_AUTH_PASSWORD`.

### Рассылки в LetterFeed и фиды в Miniflux

1. Дождаться первого письма каждой рассылки (хватит письма с подтверждением подписки) и посмотреть в Gmail адрес
   отправителя. Письмо после этого пометить непрочитанным.
2. В интерфейсе LetterFeed добавить три рассылки. "Newsletter Name" - название, "Email Addresses" - адрес
   отправителя, "Custom URL" - slug из таблицы:

   | Рассылка | Custom URL | Папка в Miniflux |
   |---|---|---|
   | Software Lead Weekly | `software-lead-weekly` | 3. Leadership |
   | Benedict Evans (еженедельная) | `benedict-evans` | 5. Strategy |
   | Money Stuff | `money-stuff` | 6. Macro |

3. Нажать "Process Now", чтобы не ждать 15 минут, и проверить фид на сервере:

   ```bash
   docker exec letterfeed python -c "import urllib.request as u; print(u.urlopen('http://127.0.0.1:8000/feeds/money-stuff').read(300))"
   ```

   Команда печатает начало XML с `<feed`. Записей в фиде нет, пока от отправителя не пришло непрочитанное письмо.
4. Импортировать [reader/feeds-newsletters.opml](reader/feeds-newsletters.opml) на странице
   `http://<LAN_IP>:8070/import`: 3 фида в папках из таблицы. Файл взять из клона репозитория на своей машине.
5. Открыть `http://<LAN_IP>:8070/feeds`: у трёх новых фидов нет ошибок. Открыть одну запись: у записей LetterFeed
   нет ссылки на оригинал ([issue #19](https://github.com/LeonMusCoden/LetterFeed/issues/19)), с Miniflux 2.3.5 это
   не проверялось. Если Miniflux записи не принимает или склеивает - это повод для отдельной задачи.

Новая рассылка: подписать ящик, добавить её в интерфейсе LetterFeed со своим slug, добавить в Miniflux фид
`http://letterfeed:8000/feeds/<slug>`, дописать в [reader/feeds-newsletters.opml](reader/feeds-newsletters.opml) и
[reader/sources.md](reader/sources.md).

### Если рассылка не приходит

| Признак | Причина | Что делать |
|---|---|---|
| в логе `letterfeed` ошибка входа IMAP (`AUTHENTICATIONFAILED`) | неверный адрес или пароль приложения, пароль с пробелами, пароль отозван | создать новый пароль приложения и сохранить в Сейфе |
| вход в интерфейс отвечает ошибкой 500 | пуст `LETTERFEED_SECRET_KEY` | вписать в Сейф вывод `openssl rand -hex 32` |
| письмо в ящике есть, записи в фиде нет | письмо прочитано, или адрес отправителя не совпал с рассылкой | пометить непрочитанным; сверить адрес в интерфейсе, "Process Now" |
| новых записей нет ни в одном фиде, в логе нет строк об опросе | опрос почты завис ([PR #38](https://github.com/LeonMusCoden/LetterFeed/pull/38)) | `docker restart letterfeed` |
| Miniflux: `no such host` или `connection refused` | `letterfeed` не запущен | `docker ps -a --filter name=letterfeed`, `docker logs --tail 50 letterfeed` |
| `Permission denied` на `/data` в логе `letterfeed` | контейнер не смог писать в каталог данных | `sudo ls -ln /srv/letterfeed`; запуск на сервере ещё не проверялся, разбирать отдельной задачей |

Отчёт `check-feeds.sh` считает фид рассылки молчащим через 30 дней без записей, как обычный фид.

### Копия и восстановление

`backup.sh` снимает `letterfeed.db` через `sqlite3 .backup`: каждый день в 3:30 и перед обновлением `letterfeed`.
Копии - `/mnt/backup/letterfeed/letterfeed-ГГГГ-ММ-ДД.db.gz`, восстановление - как у своих сервисов, в
[backup-restore.md](backup-restore.md). Без копии теряются список рассылок и старые письма в фидах: рассылки
заводятся в интерфейсе заново, прочитанные записи в Miniflux остаются.

## Доступ вне дома через Tailscale

Miniflux слушает адрес в домашней сети (`LAN_IP:8070`) и `127.0.0.1:8071`. Наружу ничего не публикуется.
Вне дома его открывает `tailscale serve`: он принимает HTTPS внутри сети Tailscale и передаёт запросы на
`127.0.0.1:8071`. На адрес в домашней сети он проксировать не умеет, поэтому в compose есть второй порт.

Tailscale ставится на сам сервер, не в Docker, и в этом репозитории не описан: `install.sh` его не ставит.

1. Завести аккаунт на https://tailscale.com и поставить Tailscale на сервер по инструкции для Ubuntu с
   https://tailscale.com/download/linux, затем `sudo tailscale up` и вход по ссылке из вывода.
2. В консоли Tailscale на странице DNS (https://login.tailscale.com/admin/dns) включить MagicDNS и ниже, в разделе
   "HTTPS Certificates", - "Enable HTTPS". Имя сервера и имя сети Tailscale после этого попадают в публичный
   журнал сертификатов: в имени сервера не должно быть личного.
3. На сервере включить прокси. С `--bg` он переживает перезагрузку:

   ```bash
   sudo tailscale serve --bg 127.0.0.1:8071
   sudo tailscale serve status
   ```

   `status` печатает адрес вида `https://<сервер>.<сеть>.ts.net`. По нему Miniflux открывается с любого
   устройства, где включён Tailscale под тем же аккаунтом.
4. Поставить Tailscale на телефон и ноутбук, войти тем же аккаунтом. В клиенте (Unread, NetNewsWire) адрес
   сервера - тот же `https://<сервер>.<сеть>.ts.net`.

Выключить: `sudo tailscale serve --https=443 off`. Дома по-прежнему работает `http://<LAN_IP>:8070`.

Не проверено на сервере: сам `tailscale serve` с Miniflux и вход клиента Unread по адресу `ts.net`. Если Miniflux
за прокси строит неверные ссылки, ему задают `BASE_URL` в `/srv/secrets/miniflux.env`; сейчас переменная не задана.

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

У RSSHub версий нет, тег образа - дата сборки, список - на
[Docker Hub](https://hub.docker.com/r/diygod/rsshub/tags). Брать вчерашнюю или более раннюю дату: сегодняшний тег
двигается до конца суток по UTC. Образы с `chromium-bundled` в имени не нужны: текущим маршрутам браузер не
требуется. Данных у `rsshub` и `rsshub-redis` нет, копия перед их обновлением не снимается.

У LetterFeed версия одна на два образа: тег у `letterfeed` и `letterfeed-ui` менять вместе, список - в
[релизах](https://github.com/LeonMusCoden/LetterFeed/releases). Схему `letterfeed.db` мигрирует `letterfeed` при
старте, копия `pre-update` снимается перед его пересозданием.

Тег `postgres:18` так не меняется: `postgres:19` создаст рядом пустой кластер в `/srv/miniflux-db/data/19`,
и Miniflux начнёт с пустой базы. Переход на новую основную версию PostgreSQL - через дамп и восстановление,
отдельной задачей.
