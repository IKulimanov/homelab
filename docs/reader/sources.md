# Источники

Состояние на 29.11.2026. Адреса фидов из `feeds.opml` открывались 28.11.2026. Маршруты RSSHub сверены с его
кодом, каналы Telegram открывались на `t.me/s/<имя>` 29.11.2026; через свой RSSHub фиды ещё не забирались.

Как забирается:
- **фид** - RSS или Atom напрямую, адрес в `feeds.opml`;
- **RSSHub** - через свой RSSHub, адрес в `feeds-rsshub.opml`; при переезде на Feedbin эти источники теряются;
- **рассылка** - письмо на отдельный ящик Gmail, дальше LetterFeed отдаёт фид, адрес в `feeds-newsletters.opml`;
  установка - [reader.md](../reader.md#рассылки). На сервере ещё не установлено, адреса отправителей не сверены.

## Новостной слой

| Папка | Источник | Как забирается |
|---|---|---|
| 1. AI | Simon Willison's Weblog | фид |
| 1. AI | AI News (smol.ai) | фид; проверить при импорте, возможно уйдёт в рассылки |
| 1. AI | One Useful Thing (Ethan Mollick) | фид |
| 1. AI | OpenAI News | фид |
| 1. AI | Google DeepMind | фид |
| 1. AI | Dwarkesh Podcast (расшифровки) | фид |
| 1. AI | Anthropic News | RSSHub, маршрут `/anthropic/news` |
| 1. AI | Telegram: Сиолошная | RSSHub, канал `seeallochnaya` |
| 1. AI | Telegram: addmeto | RSSHub |
| 2. Backend / JVM | The Pragmatic Engineer | фид |
| 2. Backend / JVM | JVM Weekly | фид |
| 2. Backend / JVM | Hacker News 300+ | фид |
| 2. Backend / JVM | Cloudflare Blog | фид |
| 2. Backend / JVM | Netflix TechBlog | фид |
| 3. Leadership | Irrational Exuberance (Will Larson) | фид |
| 3. Leadership | Software Lead Weekly | рассылка, LetterFeed, slug `software-lead-weekly` |
| 4. Startups / VC | Lenny's Newsletter | фид |
| 4. Startups / VC | Paul Graham: Essays | фид, неофициальный |
| 4. Startups / VC | Tomasz Tunguz | фид |
| 4. Startups / VC | Clouded Judgement | фид |
| 5. Strategy | Stratechery | фид |
| 5. Strategy | Benedict Evans: Essays | фид |
| 5. Strategy | Benedict Evans (еженедельная) | рассылка, LetterFeed, slug `benedict-evans` |
| 6. Macro | Noahpinion | фид |
| 6. Macro | Money Stuff | рассылка, LetterFeed, slug `money-stuff`; нужен аккаунт Bloomberg |
| 7. Geopolitics / Deep tech | ChinaTalk | фид |
| 7. Geopolitics / Deep tech | SemiAnalysis | фид |
| 8. Central Asia / Telecom | Light Reading | адрес фида не найден |
| 8. Central Asia / Telecom | Telegram: Tokhum | RSSHub |
| 8. Central Asia / Telecom | Telegram: The Tech | RSSHub |

Итого: 21 фид, 5 источников через RSSHub, 3 рассылки, 1 без адреса.

## Дополнительные папки: кандидаты

Не проверялись. В будущую газету не попадают.

| Папка | Кандидаты | Как забирается |
|---|---|---|
| Releases | Spring Boot, Spring Framework, Spring Cloud Gateway, Kafka, ClickHouse, Redis, Miniflux, RSSHub | `github.com/<owner>/<repo>/releases.atom` |
| Releases | PostgreSQL, JDK | новостные фиды проектов |
| Releases | GitHub Trending по Java | RSSHub, раз в неделю |
| Watch | 10-15 YouTube-каналов: Devoxx, Spring I/O, Dwarkesh, Y Combinator | фид канала без Shorts (плейлист `UULF...`) |
| Learning | InfoQ, блоги конференций | фид |

## Вне ридера

| Что | Где вести |
|---|---|
| Подкасты: Dwarkesh, Y Combinator Startup Podcast, Acquired, Odd Lots, The Pragmatic Engineer | Apple Podcasts |
| Подкасты по английскому: BBC 6 Minute English, Luke's English Podcast, All Ears English | Apple Podcasts |
| Курсы | список в Obsidian |
| Митапы и вебинары | календарь |
| State of AI Report, презентация Benedict Evans | раз в год вручную |
| X/Twitter | не ведём |
