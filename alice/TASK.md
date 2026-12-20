# Задание: «Голос для Алисы», этап 1

Перенесено из чата 20.12.2026, чтобы следующие сессии видели весь контекст. Отвечать Ивану по-русски, коротко.

## Цель

Одна команда на компьютере Ивана, после которой Яндекс Станция Макс произносит нужную фразу:
голосом навыка с паузами, ударениями, звуками и эффектами, или голосом персонажа из ElevenLabs.
Текст Иван пишет сам или просит сгенерировать Gemini в заданной роли. Это песочница; позже на ней вырастет
кухонный помощник, но сейчас его не делаем.

## Готово, когда проходят три проверки

После каждой команды Иван говорит «Алиса, запусти навык Говорун Фёдор» и слышит результат.

1. `say "Иван, плита скучает"` — Станция произносит текст.
2. `say --effect megaphone --sound game-win-1 "Ужин через десять минут"` — со звуком и эффектом.
3. `say --voice eleven --generate "позови ужинать в роли ворчливого шефа"` — текст написал Gemini, озвучил ElevenLabs.

## Архитектура

```
say (CLI на компьютере Ивана)
  ├─ текст: от Ивана или от Gemini
  ├─ режим alice:  собирает строку tts с разметкой
  ├─ режим eleven: ElevenLabs → mp3 → загрузка в Диалоги → tts = тег с аудио
  └─ пишет фразу в YDB
Станция: «Алиса, запусти навык Говорун Фёдор»
  └─ Диалоги → Cloud Function → читает последнюю фразу из YDB → отвечает text + tts
```

1. Навык Алисы, приватный. Бэкенд: функция Cloud Functions (`skill/`, деплой `deploy.sh`).
2. YDB serverless, одна таблица `phrases`: id, text, tts, sound_id, voice, created_at.
3. CLI `say` на Go.

## Поведение навыка

- На любой запрос отдаёт последнюю фразу из таблицы и завершает сессию (`end_session: true`). «Повтори» — её же.
- Фраз нет: «Мне пока нечего сказать».
- Всегда заполнены `text` (без разметки) и `tts`.
- Одно чтение из базы, никаких внешних вызовов: на ответ 4,5 секунды.

## Речь (документация Диалогов, декабрь 2026)

- Ударение `+` перед гласной. Пауза `sil <[500]>`.
- Звук: `<speaker audio="alice-sounds-game-win-1.opus">`.
- Эффект: `<speaker effect="megaphone">текст<speaker effect="-">`: behind_the_wall, hamster, megaphone,
  pitch_down, psychodelic, pulse, train_announce. На голосе Алисы не работают: в навыке выбран другой голос.
- Своё аудио: `<speaker audio="dialogs-upload/{skill_id}/{sound_id}.opus">`. До 120 с, до 5 МБ, MP3/WAV/OGG, всего 1 ГБ.
- Загрузка: `POST /api/v1/skills/{skill_id}/sounds` с OAuth-токеном автора; готовность — `isProcessed` в GET.
- Функции для навыков не тарифицируются. YDB serverless: бесплатно 1 000 000 операций и 1 ГБ в месяц.

## CLI `say`

```
say [флаги] "текст"
  --voice alice|eleven     по умолчанию alice
  --effect <имя>           эффект на всю фразу (только alice)
  --sound <имя>            звук из библиотеки перед фразой (только alice)
  --raw                    текст уже с разметкой tts
  --generate "<задание>"   текст пишет Gemini
  --persona <имя>          роль для Gemini и голос ElevenLabs, по умолчанию chef
  --preview                eleven: проиграть mp3 на компьютере и не отправлять
say gc                     удалить старые звуки
```

Режим eleven: ElevenLabs TTS (модель с хорошим русским и эмоциями — свериться с актуальной документацией)
→ mp3; длиннее 120 с — не отправлять; загрузка в Диалоги, ожидание `isProcessed`, запись в YDB;
кэш хэш(текст, голос, модель) → sound_id.

Персонажи: `personas/<имя>.md` — характер, манера, голос ElevenLabs, модель. Первый `chef`: ворчливый, но добрый
шеф-повар, коротко, подкалывает; выдуманный. Gemini возвращает текст до 300 символов без эмодзи и скобок,
для alice ещё вариант с разметкой (паузы, ударения, один-два звука).

## Секреты

Всё в `alice/.env` (в `.gitignore`). Ключи не выводить в терминал и не вставлять в код.
`ELEVENLABS_API_KEY`, `GEMINI_API_KEY`, `DIALOGS_OAUTH_TOKEN`, `SKILL_ID`, параметры YDB, ключ сервисного аккаунта.

## Порядок работы (после каждого шага — проверка Иваном на Станции)

0. Документация. Сделано, итоги в `NOTES.md`.
1. Навык-попугай с зашитой фразой. Функция задеплоена, тестовый чат Диалогов отвечает. Осталось опубликовать
   навык (статус «Черновик») и проверить на Станции.
2. YDB, таблица, `say "текст"`. Проверка 1.
3. `--effect`, `--sound`, `--raw`. Проверка 2.
4. ElevenLabs, загрузка звука, кэш, `--preview`. Проверка голосом персонажа.
5. Gemini, персонаж `chef`, `--generate`. Проверка 3.
6. README на одну страницу.

Не делать: Home Assistant, запуск без голосовой команды, Telegram-бот, рецепты, КБЖУ, Glovo.

## Документация

- https://yandex.ru/dev/dialogs/alice/doc/ru/deploy-ycloud-function
- https://yandex.ru/dev/dialogs/alice/doc/speech-tuning.html
- https://yandex.ru/dev/dialogs/alice/doc/ru/speech-effects
- https://yandex.ru/dev/dialogs/alice/doc/ru/sounds
- https://yandex.ru/dev/dialogs/alice/doc/ru/resource-sounds-upload
- https://yandex.ru/dev/dialogs/alice/doc/wait-response.html
- https://yandex.cloud/ru/docs/billing/concepts/serverless-free-tier
- https://elevenlabs.io/docs
