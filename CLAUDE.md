# CLAUDE.md

## Форк IScreation (читать первым)

Это форк `MHSanaei/3x-ui` → `oxsidee/3x-ui` (публичный). Всё ниже про форк
важнее upstream-разделов, если они расходятся. Схема серверов, адреса, порты и
каскад описаны в `CLAUDE.local.md` (не в git, только на машине владельца).

### Ветки и обновления
- Основа — тег `v3.11.0` (эта версия стоит на всех серверах, схема БД совпадает).
- `iscreation` — рабочая ветка, из неё собирается главный сервер. Каждая
  доработка — отдельная ветка `feat/...` от `iscreation`, затем merge в `iscreation`.
- `main` форка не трогаем: это зеркало upstream.
- Remote `upstream` = `https://github.com/MHSanaei/3x-ui.git`. Обновление
  версии: `git fetch upstream --tags`, merge нужного тега в `iscreation`,
  прогон тестов, проверка миграций БД (новые колонки из форка должны сохраниться).

### Доработки форка
1. **Скрытие участников балансировщика подписки** (`feat/sub-balancer-hide-members`).
   - Поле `SubBalancer.HideMembers` → колонка `sub_balancers.hide_members`
     (default false, добавляется AutoMigrate). API-форма `hideMembers`,
     переключатель «Скрывать участников» в Settings → Sub Balancers.
   - JSON (`internal/sub/json_service.go`, `appendBalancerEntries`): документы
     участников удаляются, если документ балансировщика отрендерен.
   - Clash (`internal/sub/clash_service.go` + `buildClashBalancerGroups`):
     для каждого включённого балансировщика группа `url-test`
     (leastPing/leastLoad) или `load-balance` (random/roundRobin) с именем
     балансировщика; при `hideMembers` участники убираются из селектора `PROXY`.
     Прокси с именем, совпадающим с группой, переименовывается (`-2`).
     Принадлежность прокси инбаунду идёт через параллельный срез `owners`.
   - Raw/base64 (`internal/sub/service.go` + `rawBalancerSkips`): из участников
     остаётся один инбаунд, случайный среди тех, чья нода `online` и `enable`
     (локальный инбаунд считается онлайн).
   - Общие хелперы: `internal/sub/sub_balancer_members.go`.
     Тесты: `internal/sub/sub_balancer_hide_test.go`,
     `internal/web/controller/sub_balancer_test.go`,
     `frontend/src/test/sub-balancer-form-modal.test.tsx`,
     `frontend/src/test/sub-balancers-tab-toggle.test.tsx`.
   - Ловушка: переключатель «Включён» в списке шлёт полную строку, поэтому
     обязан передавать `hideMembers` (иначе сбросит флаг).
2. **Лимиты на подключение** (`feat/connection-limits`).
   - `client_inbounds` получил `total_gb`, `limit_ip` (лимиты пары
     клиент–инбаунд) и `up`, `down` (трафик этой пары). 0 — без отдельного лимита.
   - Каждый клиент VLESS/VMess/Trojan/Shadowsocks на инбаунде ноды уходит на ноду
     под служебным email `<email>~<тег инбаунда на ноде>` с лимитами пары.
     Ноды остаются на обычном upstream и применяют лимиты штатно (трафик, IP + fail2ban).
   - Подмена в одной точке: `internal/web/runtime/connection_limits.go`
     (`ConnectionLimitResolver`, регистрируется в `web.go`) — её вызывают
     `wireInbound`, AddClient/UpdateUser/DeleteUser/DeleteClient, сбросы трафика,
     снимок трафика и списки IP в `remote.go`.
   - Обратный перевод снимка ноды — `service/connection_limits.go`
     (`TranslateSnapshot`): служебные email превращаются в обычный, трафик всех
     подключений клиента на ноде складывается в общий счётчик, жизненный цикл
     (enable/total/expiry) берётся с главной, трафик пары пишется в `client_inbounds`.
     Исчерпание/восстановление пары помечает ноду dirty → перепуш с enable.
   - Только инбаунды на нодах: для локальных `SetConnectionLimits` возвращает ошибку.
   - API: `POST /panel/api/clients/:email/connectionLimits`, лимиты отдаются в
     `GET /clients/get/:email` (`connectionLimits`). UI — вкладка «Лимиты подключений»
     в форме клиента.
   - Лимит IP за CDN работает только при передаче реального IP
     (`sockopt.trustedXForwardedFor`), иначе fail2ban заблокирует узлы CDN.
3. **Срок и HWID на уровне подключения, общие лимиты клиента убраны**
   (`feat/connection-expiry-hwid`).
   - `client_inbounds` получил `limit_hwid` и `expiry_time` (мс; < 0 — длительность,
     стартующая с первого использования, её активирует нода, главная забирает
     абсолютный срок из снимка). Сеялка `ClientLimitsMovedToConnections`
     (`internal/database/connection_limits_seed.go`) один раз обнуляет общие лимиты
     клиентов (total/IP/HWID/expiry) в `clients`, `client_traffics` и settings инбаундов.
   - Подписка (`internal/sub/connection_limits.go`, фильтр в `matchingClients`):
     истёкшее подключение не попадает в подписку; с `limit_hwid` подключение
     получают только первые N устройств подписки по `client_hwids.first_seen`,
     запрос без HWID его не получает. Исчерпанный трафик — подключение остаётся
     в списке, но выключено на ноде.
   - Happ не получает `Subscription-Userinfo`, Incy получает `Subscription-Userinfo: 0`
     (без заголовка Incy показывает старый трафик из кэша). Лимиты обоим идут в
     объявлении `Announce` (base64, до 200 символов, `ConnectionLimitsBanner` +
     `clampRunes`). Incy дополнительно получает `Banner-Text`, но показывает его
     только провайдерам с Incy Premium.
   - Список клиентов отдаёт `connectionLimits` (только подключения с лимитами);
     в таблице колонка трафика — `ClientConnectionTraffic`: свёрнуто показывает
     подключение с наименьшим остатком, развёрнуто — все.
   - В форме клиента нет общих полей трафика, IP, HWID, срока, старта после первого
     использования и продления срока; всё это — во вкладке «Лимиты подключений».
   - Страница подписки получает `connectionLimits` (шаблон и `?format=info`):
     `remark`, `totalByte`, `usedByte`, `expiryTime`, `expired`, `limitIp`, `limitHwid`
     (`ConnectionLimitsView`). Тема IScreation (`~/PET/iscreation-sub-theme`, не в git)
     показывает их вместо общих «Трафик / Осталось / Действует до».

4. **Скорость подключения** (`feat/connection-speed`).
   - `client_inbounds.speed_limit` и `clients.speed_limit` (Мбит/с, 0 — без
     ограничения), поле клиента `speedLimit`. Главная передаёт его на ноду вместе
     с остальными лимитами пары; лимит отдельно на загрузку и отдачу, общий для
     всех устройств подключения. Только инбаунды на нодах.
   - Нода: `SyncSpeedLimits` (job раз в 2 с) пишет `bin/speed_limits.json`
     (`email → байт/с`), путь уходит в Xray через `XRAY_SPEED_LIMITS`.
   - Xray: патч `xray-speed-limit/speed-limit.patch` (ограничитель в диспетчере,
     для лимитированных подключений отключается splice), сборка —
     `xray-speed-limit/build.sh <выходной файл>`. Тег и коммит Xray зашиты в
     скрипте: при смене версии Xray в upstream обновить их и переложить патч.
   - XHTTP `packet-up` (так работает «(БС)» за CDN): ограничивается только
     скачивание. Клиент шлёт пакеты, не дожидаясь ответа, и притормаживание
     чтения переполняло очередь XHTTP и рвало сессию. `stream-up`, `stream-one`
     и остальные транспорты ограничиваются в обе стороны.
   - Смена значения действует на новые и уже открытые соединения; соединение,
     открытое без лимита с Vision (splice), получит лимит только после переподключения.
   - Смена версии Xray из панели при сборке с патчем запрещена (маркер
     `bin/xray-speed-limit`).
   - Сеялка `ClientLimitsMovedToConnections` не трогает служебные email
     `<email>~<тег>`, иначе первая установка форка на ноду обнулила бы лимиты.
5. **Релизы и автообновление** (`feat/connection-speed`).
   - Тег `isc-<версия>-<номер>` (например `isc-3.11.0-1`) запускает
     `.github/workflows/fork-release.yml`: тесты, сборки linux amd64/arm64 с
     патченным Xray, образ `ghcr.io/oxsidee/3x-ui`, релиз. Версия панели —
     `3.11.0-isc.1`. Теги `v*` не использовать: на них срабатывают upstream-сборки.
   - Обновление нод: `internal/web/service/panel/fork_update.sh` (встроен в
     бинарь, проверяет sha256, меняет панель/Xray/mtg, `migrate`, откат при сбое).
     Используется кнопкой обновления, обновлением нод с главной, меню `x-ui` и
     задачей автообновления (раз в 30 мин, настройка `panelAutoUpdate`,
     включена по умолчанию; повтор той же версии не чаще раза в сутки).
   - Временная папка скрипта — `/var/tmp`, не `/tmp` (на нодах `/tmp` мал);
     до замены файлов проверяется свободное место.
   - Docker: контейнер запускается через `docker-run.sh`. Панель кладёт релиз в
     `/etc/x-ui/release/pending` и завершается, скрипт применяет его, при сбое
     за 20 с откатывает, удачный хранит в `release/current` и накладывает после
     пересоздания контейнера (пока образ старее). Признак — `XUI_DOCKER_UPDATER=1`;
     без него (старый образ, `docker exec`) обновление отказывается.
     Alpine и сам `docker-run.sh` обновляются только вместе с образом.

6. **Темы панели** (`feat/panel-theme`).
   - Настройка `panelTheme` (`default` | `iscreation`), выбор в Settings →
     Панель, общая для всех пользователей. Сервер передаёт её как
     `window.X_UI_THEME` в `index.html` и `login.html`; применяется без
     перезапуска. Страница подписки её не получает (у неё своя тема
     `subThemeDir`).
   - Дизайн-система в `frontend/src/themes/`: `iscreation/antd.ts` (токены Ant
     Design, включая пресетные цвета меток), `iscreation/theme.css` (всё под
     `html[data-ui-theme='iscreation']`), `BrandLogo`, `PageHeading`,
     `colors.ts` (`themedColor` для цветов, заданных в коде и на canvas).
   - Тема только тёмная: переключатель светлая/тёмная скрыт, сохранённый выбор
     не теряется.
   - Новый экран: `<PageHeading />` первым в `content-area`; цвета — через
     токены Ant Design или `themedColor`, иначе они не перекрасятся.
   - Шрифты Inter Tight и JetBrains Mono из `@fontsource-variable/*` (CSP
     запрещает Google Fonts).
   - Брендбук — источник правил; эталонная разметка знака — `.mk` и `.lock`.
   - Фон как в теме подписки (`BrandBackdrop`: сетка, свечение, орбиты, зерно)
     и liquid glass (переменные `--glass-*` в `theme.css`). Фон страниц и таблиц
     прозрачный, вложенные карточки без размытия.
   - Фирменный курсор из брендбука убран по решению владельца, не возвращать.

7. **Мастер каскадных нод** (`feat/cascade-nodes`).
   - Страницы `/panel/cascade` и `/panel/ssh`, API `/panel/api/cascade/*`,
     пакет `internal/web/service/cascade`.
   - Топология не хранится, а вычисляется: связь «мост → выход» — это vless-outbound
     в `xrayTemplateConfig` ноды, ведущий на адрес и порт инбаунда другой ноды.
     Инбаунд моста относится к выходу по правилам маршрутизации ноды
     (`Template.DefaultRoute`). Шаблон нод читается и пишется через их API
     (`runtime.Remote.GetXraySetting` / `SaveXraySetting` / `TestOutbound`),
     нужен admin-токен.
   - SSH-доступы — модель `SshAccess`; секреты зашифрованы ключом
     `<папка БД>/ssh-access.key` (в бэкап БД он не входит, после переноса на
     другой сервер пароли нужно ввести заново). Ключ сервера запоминается при
     первом подключении.
   - Установка ноды — `node_install.sh` по SSH: релиз той же версии, что у
     главной, самоподписанный сертификат с закреплением на главной, токен
     `iscreation-master`. Upstream-панель переводится на форк через
     `fork_update.sh`.
   - Добавление: панель → нода → служебные клиенты `relay-<мост>-<выход>` →
     маршруты → инбаунды (на мостах скрыты из подписки) → ожидание применения →
     проверка связи → публикация и балансировщик. Непроверенный путь в подписку
     не попадает. Повторный запуск продолжает с места сбоя.
   - Удаление строго в обратном порядке: балансировщик → инбаунды → маршруты
     (только после того, как нода применила удаление, иначе трафик выйдет с IP
     моста) → служебные клиенты → инбаунды ноды → нода → панель на сервере →
     проверка оставшихся путей.
   - Один выход — один порт на всех мостах и один балансировщик с
     `hideMembers`; в балансировщик входят только инбаунды одного выхода.
     Разделы «Проверка» и «Исправить» на странице каскада следят за этим.
   - Инбаунды за CDN (listen на loopback) на новом мосту создаются скрытыми,
     nginx и источник CDN настраиваются вручную.
   - Лимиты подключения копируются, но расход считается отдельно на каждом мосту.
   - Пока идёт операция, автообновление панели не запускается.

### Правила владельца (перекрывают upstream)
- Никаких комментариев в коде, скриптах и SQL. Upstream-правило «до 2 строк»
  для форка не действует: новый код пишем без комментариев.
- Тексты пользователю — по-русски, коротко и нейтрально.

### Локальная сборка и тесты
- Нужны Go 1.27 (`GOTOOLCHAIN=auto` скачивает его сам) и Node 26.
- Перед Go-командами `make dist-stub`; фронт: `cd frontend && npm ci`.
- Быстрые проверки: `go test ./internal/sub/ ./internal/web/controller/`,
  `cd frontend && npx vitest run --project unit --project components`,
  `npx tsc --noEmit -p .`, `make gen-check` (после `make gen` и коммита).
- `TestNextWeeklyRenewal_RepeatedMidnight` падает и на чистом v3.11.0
  (переход на летнее время в локальной TZ) — к форку не относится.
- Storybook-проект vitest требует `npx playwright install chromium`.

### Деплой
- Релиз: merge в `iscreation`, затем тег `isc-<версия>-<номер>` и push тега.
- Главная панель: Docker, `image: ghcr.io/oxsidee/3x-ui:latest` (пакет
  публичный). Обновляется сама, как ноды; образ нужно один раз скачать вручную
  (`docker compose pull && docker compose up -d`), чтобы получить `docker-run.sh`.
- Ноды (RU/NL): этот же форк. Первый переход с upstream — бэкап БД ноды, затем
  `bash <(curl -fLs https://raw.githubusercontent.com/oxsidee/3x-ui/iscreation/internal/web/service/panel/fork_update.sh)`;
  дальше нода обновляется сама.

---

Operational guide for AI agents working in this repo. Long-form human docs:
`CONTRIBUTING.md` (setup, testing philosophy) and `frontend/README.md`.
Read those before large changes. This file is the short, must-follow version.
For a deep navigation map (request lifecycle, cron-job table, symptom → file
index, layering rules), read `docs/architecture.md` on demand — do not guess
file locations when it can answer in one hop.

## Stack
- Backend: Go 1.27 (`module github.com/mhsanaei/3x-ui/v3`), Gin, GORM.
  Runs Xray-core as a managed child process (`internal/xray/process.go`) and
  imports `github.com/xtls/xray-core` for config types + gRPC stats/handler/router
  API. MTProto inbounds run a second managed child — the `mtg-multi` binary
  (a multi-secret mtg fork — NOT a Go dependency; its prebuilt release binary is
  fetched at image/release build time by `DockerInit.sh` + `release.yml`,
  panel-side code in `internal/mtproto/`) — outside Xray, one process per inbound
  serving each
  client's FakeTLS secret via the fork's `[secrets]` section (plus per-client
  ad-tags via `[secret-ad-tags]` and per-client data quota / expiry via
  `[secret-limits]`, mapped from the client's `totalGB`/`expiryTime`). Client,
  ad-tag and quota/expiry edits are hot-applied through the fork's management API
  (`PUT /secrets`, bearer-token guarded) so connections survive; the manager
  falls back to a process restart on older binaries. A client's panel-side
  traffic reset also calls `POST /secrets/{name}/reset-quota` so a renewed client
  is not re-blocked by the sidecar's quota counter.
- Storage: SQLite by default (`/etc/x-ui/x-ui.db` on Linux; the executable dir on
  Windows), PostgreSQL optional (`XUI_DB_TYPE` / `XUI_DB_DSN`). The CGo SQLite
  driver (`mattn/go-sqlite3`) needs a C compiler — `CGO_ENABLED=0` builds fail.
- Frontend: React 19 + Ant Design 6 + Vite 8 + TypeScript in `frontend/`,
  built into `internal/web/dist/` (gitignored) and embedded via `embed.FS`.

## Repo map
- `main.go` — entry point + `x-ui` CLI (run, migrate, migrate-db, encrypt-tokens, setting, cert).
- `internal/config/` — env parsing (XUI_DEBUG, XUI_LOG_LEVEL, XUI_LOG_FOLDER,
  XUI_BIN_FOLDER, XUI_SKIP_HSTS, XUI_PORT, XUI_DB_*).
- `internal/database/` + `internal/database/model/` — GORM schema (~24 models;
  Inbound, Client, Setting, User are the core), inbound Protocol enum,
  AutoMigrate + hand-written migrations in `db.go`.
- `internal/xray/` — Xray child-process lifecycle, config generation, gRPC API.
- `internal/xray/geodata/` — streaming geosite/geoip `.dat` reader (cached
  category index + paged entries) and `geosite:`/`geoip:`/`ext:` token parsing.
- `internal/mtproto/` — MTProto inbounds via the bundled `mtg-multi` binary.
- `internal/tuic/` — TUIC v5 inbounds: `tuic-server` sidecar supervisor, native Go UDP relay traffic metering.
- `internal/amneziawg/` — AmneziaWG protocol shape: instance/peer derivation
  from an inbound, 3.1 obfuscation param generation + validation, port-forward
  spec parsing.
- `internal/amneziawgnet/` — embedded AmneziaWG runtime: amneziawg-go device
  over a gVisor userspace netstack, per-inbound reconcile manager, TCP/UDP
  relay into a loopback per-peer-auth SOCKS5 Xray inbound, port-forward
  listeners, per-peer IPv6 egress aliases.
- `internal/pia/` — PIA WireGuard protocol client (auth, signed server list, `/addKey`).
- `internal/sub/` — subscription server (raw / JSON / Clash).
- `internal/eventbus/` — in-process pub/sub (outbound/node health, xray.crash,
  cpu.high, memory.high, login.attempt).
- `internal/logger/`, `internal/util/` (link, crypto, sys, ldap, …),
  `internal/tunnelmonitor/` — shared infrastructure.
- `internal/web/` — Gin server (embeds `dist/` + `translation/`).
  - `controller/` — panel + REST API handlers; OpenAPI at /panel/api/openapi.json.
  - `service/` — business logic (InboundService, SettingService, XrayService,
    node sync); subpackages tgbot/, discord/, email/, outbound/, panel/, integration/.
  - `job/` — 19 cron jobs (traffic, fail2ban IP-limit, node heartbeat/sync, LDAP,
    CPU/memory watchdogs, …); full table in `docs/architecture.md` §5.4.
  - `middleware/`, `entity/`, `global/`, `session/` (CSRF), `network/`,
    `runtime/` (master/sub-node over mTLS), `websocket/`.
  - `mcp/` — MCP server at `POST /panel/api/mcp` (official go-sdk, stateless).
    Tools never call services: each re-enters the router via `dispatcher.call`
    with the caller's credentials, so auth, scopes and `runtime.Runtime` apply.
    One file per toolset (`tools_<set>.go`, `?toolsets=` filter); every tool
    needs a `toolCase`, or `TestToolsHitDocumentedRoutes` fails. Niche routes
    stay reachable through `call_api` instead of getting their own tool.
  - `locale/` + `translation/` — i18n, 14 embedded locale JSON files.
- `frontend/` — React + TS source (see `frontend/CLAUDE.md`).
- `tools/openapigen/` — Go generator that emits frontend types + Zod/JSON schemas
  into `frontend/src/generated/` from Go structs. The OpenAPI doc itself
  (`frontend/public/openapi.json`) is assembled from those + `endpoints.ts` by
  `frontend/scripts/build-openapi.mjs`.
- `docs/` — separate Next.js/Fumadocs site (pnpm, own CI in `docs-ci.yml`,
  outside `make verify`). Holds a THIRD independent implementation of
  link/subscription generation in `docs/lib/xray/` — check it whenever
  share-link or install-command output changes.

## Hard rules (non-negotiable)
- Correct fix over small fix. Find the root cause and fix it the right way, however
  much code that takes. Size the change by what the correct fix needs, never by
  line count: when the right fix spans many files, or needs a migration, a shared
  helper or a new abstraction, write it. A guard that hides the symptom while the
  cause survives is the wrong fix, however small. Two limits remain:
  - Everything added must be something the correct fix needs. No speculative
    knobs, unused extension points or "while I was here" rewrites. Unrelated
    refactors and cleanups go in their own commit.
  - Stop and ask only when the right fix needs a decision the code cannot answer:
    a deliberate user-visible behaviour change, or two sound designs with a real
    trade-off. Ask with a recommendation. Size alone is never a reason to stop,
    defer or ship a smaller patch.
- Comments in committed Go/TS: 2 lines MAX per comment block. Make the name
  carry the meaning first and rename rather than annotate; spend the 2 lines on
  the *why* a name cannot hold — an invariant, an issue number, a non-obvious
  constraint. Exempt: `//go:build`, `//go:generate`, and other directives.
  HTML `<!-- -->` is fine. (A linter cannot enforce this — you must.)
- New `g.POST`/`g.GET` in `internal/web/controller/` REQUIRES a matching entry
  in `frontend/src/pages/api-docs/endpoints.ts`, then `make gen` (or
  `cd frontend && npm run gen`). Hand-maintained but pinned both ways by
  `TestRouteRegistryContract` (`internal/web/routes_contract_test.go`): a missing
  OR stale entry fails `make test-go`. Scope: `/panel/api/*` + a few session
  routes; sub-server routes are exempt.
- Response examples come from Go struct `example:` tags via `tools/openapigen` —
  never hand-write them. A new struct must be added to openapigen's `StructAllow`
  allowlist (`tools/openapigen/main.go`) or it is silently omitted from
  schemas/examples (and `build-openapi.mjs` then fails on the missing schema).
- A new or renamed endpoint has a FOURTH step: copy
  `frontend/public/openapi.json` → `docs/public/openapi.json`, then
  `cd docs && pnpm gen:api` to refresh the MDX under
  `docs/content/docs/en/reference/api/`. The `codegen` job and `make verify`
  fail on a stale copy, and `docs-ci.yml` fails on stale MDX.
- A new English i18n key goes in EVERY locale JSON in `internal/web/translation/`
  (14 files) AND must be referenced from `frontend/src` or Go in the SAME commit —
  `frontend/src/test/i18n-dead-keys.test.ts` fails both ways. It is a frontend
  test, so run `npm test`, not just `make test-go`. At runtime the frontend falls
  back to en-US; Go (`internal/web/locale/`) returns "" for an unknown key.
- DB / model changes require a migration in `internal/database/db.go`.
- Every state-changing inbound/client op dispatches through `runtime.Runtime`
  (`internal/web/runtime/`) — never straight to `internal/xray/api.go`, never from
  a controller or cron job. A direct call passes every local test and silently
  breaks every multi-node deployment. Other layering rules: `docs/architecture.md` §8.
- Conventional commits: `type(area): short imperative summary`, then a body
  explaining the why. Types in use: `fix`, `feat`, `chore`, `refactor`, `perf`,
  `docs`, `style`.

## Tests: TDD, and only tests that can fail (Go and frontend)
- Work red → green → refactor.
  - Bug: turn the reproduction into a test first, and watch it fail for the
    reported reason.
  - Feature: write the test for the first behaviour before writing its code.
  - Then write the code that makes it pass, and refactor with the suite green.

  If a test was written after the code, prove it anyway: revert the code, watch
  the test go red, then restore. A test that passes either way is worse than no
  test. It certifies nothing, and then gets cited as proof the fix works.
- Every test must name the failure it catches. When no test can reach a change
  (workflow YAML, pure wiring, layout), say so and name the command that
  demonstrates it. Never write a stand-in test.
- Fake tests are forbidden. Delete any you write or meet in the code you touch:
  - tests of a getter, a constant, a rename, a pure map lookup, or an input the
    function can never receive;
  - tests that restate the implementation, such as recomputing the expected
    value with the same formula or asserting that a mock was called exactly the
    way the code calls it;
  - mocking the unit under test, or mocking so much around it that the real
    code path never runs;
  - assertions too weak to fail: `err != nil`, `len > 0`, `toBeDefined()`, or
    `not.toThrow()` alone;
  - golden files or snapshots regenerated to match whatever the code now outputs;
  - extra cases that exercise no distinct branch, and tests written to raise
    coverage.

  One real test that drives the bug through the actual code path beats five
  that restate the code.

## Go conventions
- Stdlib `testing` only (no testify). Table-driven, `t.Run` subtests,
  `t.Helper()` on helpers. Assert the exact value / typed error / emitted
  string, never just `err != nil`. Prefer real deps over mocks: throwaway DB via
  `dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))`
  (`internal/database/dbtest`: copies a once-migrated template and registers
  `CloseDB` cleanup; a fresh `database.InitDB` costs ~7x more, ~850ms under
  `-race`); `httptest` for HTTP. Keep `database.InitDB` for reopening a file or
  migrating a hand-built legacy DB. `internal/sub`'s `initSubDB(t)` is the template.
- Code must pass `golangci-lint run` (gofumpt + goimports formatting): `make lint`.
- Postgres, xray-gRPC-e2e, master+node and scale tests `t.Skip` unless
  `XUI_TEST_PG_DSN`, `XUI_DB_TYPE`+`XUI_DB_DSN`, `XRAY_E2E_BINARY`,
  `XUI_NODE_E2E_BINARY` or `XUI_SCALE_TEST` is set — a green `go test ./...`
  does not mean those paths ran.

## Frontend conventions (summary; full version in frontend/CLAUDE.md)
- Ant Design 6 only — no Tailwind/shadcn. Targeted tweaks, not rewrites.
- TS strict; `@typescript-eslint/no-explicit-any` is an error. Zod schemas in
  `src/schemas/` are the source of truth; infer types with `z.infer`, never
  hand-write. Do not edit `src/generated/`.
- Node 26 (`.nvmrc`) — `make gen` imports `.ts` directly and needs its type
  stripping; Node 22 dies with `ERR_UNKNOWN_FILE_EXTENSION`. `npm test` includes
  a headless-Chromium Storybook project, so run
  `npx playwright install --with-deps chromium` once or `make verify` fails.
- Editing `frontend/src` does NOT change what users see until the Vite build is
  regenerated into `internal/web/dist/`. In `XUI_DEBUG=true`, HTML is served from
  the frozen embedded FS but JS/CSS off disk — after `npm run build` you MUST
  restart `go run .` or you get a blank page with 404s.
- After touching share-link logic (`src/lib/xray/`), run `npm run test` (golden
  fixtures); regenerate snapshots (`npx vitest run -u`) only for intentional
  output changes, never to make a red test green.

## Build, test, verify
A fresh clone has no `internal/web/dist/`, so a bare `go build ./...` dies with
`pattern all:dist: no matching files found` while ~35 other packages pass — it
reads as a broken repo, not a missing step. Run `make dist-stub` once; every
`make` Go target already depends on it, which is why `make test-go` beats
`go test ./...`. Run `make help` for all targets. The local gate:

    make verify   # gen-check + lint + typecheck + test + build + build-storybook + docs-openapi-check

That is the *fast* gate, not all of CI. `ci.yml` also runs `make race`,
`make vulncheck`, a live-Postgres job (where a SKIP counts as a failure),
`make node-e2e` (a real master and node panel, `internal/nodee2e/`),
`make xray-e2e` (the `XRAY_E2E_BINARY` tests against the core pinned in `go.mod`,
run as a real child process) and a 30s fuzz smoke on
`FuzzParseLink`/`FuzzDecodeCertPin` — run those locally when you touch
DB/dialect, node sync, the Xray gRPC API or hot apply, or parser code. Node sync has two layers: every
`runtime.Remote` call gets a cell in `internal/web/node_contract_test.go` (fast,
in `make test-go`; a method without one fails it), and a multi-tick flow (cron,
adopt, node down) gets one in `internal/nodee2e/node_sync_test.go`.

Common targets: `make gen` (regenerate Zod/OpenAPI), `make lint` (Go + frontend),
`make test` (Go `-shuffle=on` + frontend), `make race`, `make build`. See `Makefile`.

## Definition of done (before opening a PR)
1. `make verify` passes — its `gen-check` already runs `make gen` and fails on a
   dirty `frontend/src/generated` / `frontend/public/openapi.json`.
2. Diff is focused; refactors are separate from feature work.
