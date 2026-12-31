# nfqws-rework — план

## Цель
Отдельный сервис для Keenetic/Entware (aarch64), который управляет `nfqws2` (существующий бинарь) без изменений оригинального `S51nfqws2` и `/opt/etc/nfqws2/*`.
Одновременно активен только один сервис: либо оригинал, либо rework.

Цель не только YouTube: общий DPI-bypass по классам трафика (web, video-cdn, api, messengers, udp-voice/games и т.д.).

## Ограничения
- Оригинальный `nfqws2` не ломаем и не редактируем.
- Один активный обработчик пакетов в один момент времени (иначе двойная обработка NFQUEUE/iptables).
- Рабочая среда роутера: Keenetic + Entware, aarch64, busybox/ash, `lighttpd`/`nginx`, `php8-cgi`, `curl`, `iptables`, `nfqws2` уже установлен.
- Веб-морда обязательна.

## Референсы
- `awg-manager` (локально на роутере): модель каталога/списков (`id/name/domains/subnets/manual*/enabled/...`), web-управление, json-конфиги.
- `b4` (https://github.com/DanielLavrushin/b4): sets, стратегии, discovery/автоподбор, watchdog, traffic/мониторинг, web UI.

## Архитектура

### Компоненты
1. **Go-бинарь `nfqws-rework`** (linux/arm64, single binary)
   - HTTP API + встроенная web-морда (embedded static).
   - Управление конфигом, каталогом, стратегиями, профилями.
   - Сборка cmdline `nfqws2`, dry-run, apply/restart/rollback.
   - Автоподбор стратегии (probe).
   - Watchdog и проверки здоровья.
   - Проверка/скачивание обновлений компонентов/блобов.

2. **Init-скрипт** `/opt/etc/init.d/S60nfqws-rework`
   - start/stop/restart/status.
   - Не конфликтует с `S51nfqws2`.

3. **Данные** `/opt/etc/nfqws-rework/`
   - `config.json` — глобальные настройки.
   - `catalog.json` — каталог сервисов/сайтов.
   - `sets.json` — карточки/наборы (активные правила).
   - `strategies.json` — стратегии (пресеты + пользовательские).
   - `runtime/state.json` — состояние/последний результат.
   - `lists/` — сгенерированные hostlist/ipset.
   - `blobs/`, `lua/` — управляемые копии/ссылки на компоненты (или ссылки на оригинал).

4. **Логи/рантайм** `/opt/var/run/`, `/opt/var/log/nfqws-rework/`

### Разделение с оригиналом
- Свой NFQUEUE: `301` (оригинал `300`).
- Свои iptables-цепочки: `nfqwsr_out`, `nfqwsr_post`, `nfqwsr_pre`.
- Свой mark/исключение: отдельные значения.
- Свой pid/log/conf.
- Бинарь `nfqws2` используется read-only (`/opt/usr/bin/nfqws2`).
- Lua/blobs по умолчанию read-only из `/opt/etc/nfqws2/` (можно переопределить/обновлять в своём каталоге).

## Модель данных

### Catalog item (сервис/сайт)
- `id`, `name`, `group` (video, social, messenger, gaming, web, custom)
- `domains[]`, `subnets[]`, `ports` (optional)
- `source` (builtin/manual/imported)
- `description`, `updated_at`

### Set / карточка
- `id`, `name`, `enabled`
- `targets`: `catalog_ids[]`, `domains[]`, `subnets[]`, `excludes[]`
- `protocols`: tcp/http/tls/quic/udp
- `ports`: tcp/udp
- `strategy_id` или inline strategy override
- `auto_pick` настройки
- `notes`, timestamps

### Strategy
- `id`, `name`, `type` (tcp/quic/udp/custom)
- `args` (nfqws2 lua-desync chain / raw args)
- `params` (редактируемые поля)
- `builtin` bool
- `tags`, `description`

## MVP (готовность по критерию пользователя)

### Обязательно
- [x] Каталог: добавить сервис/сайт/IP из каталога.
- [x] Карточка вручную: создать/редактировать/вкл-выкл/удалить.
- [x] Стратегии: выбрать из списка, изменить, создать с нуля.
- [x] Автоподбор: запустить подбор рабочей стратегии для карточки/цели.
- [x] Watchdog: следит за процессом/правилами/доступностью, перезапуск/автодействие.
- [x] Логирование: журнал событий + лог nfqws2 + debug по запросу.
- [x] Мониторинг: статус, счётчики, последние проверки, история автоподбора.
- [x] Обновления: проверка обновлений компонентов/блобов и скачивание (с подтверждением/авто-режимом).
- [x] Безопасное переключение: original stop/start, rework stop/start, rollback.

### Плюшки (после MVP)
- импорт/экспорт конфигурации
- бэкап/восстановление
- dry-run diff (что изменится)
- профили «дом/игры/стрим»
- метрики по доменам/срабатываниям
- уведомления (web/log)

## Этапы реализации

### Этап 0 — Каркас (сейчас)
- структура проекта
- Go module, конфиг-модель, storage
- встроенный HTTP сервер + пустая web-морда
- дефолтные catalog/strategies

### Этап 1 — Управление nfqws2
- генератор cmdline/профилей
- dry-run/apply/stop/status
- init-скрипт и switch-скрипты
- раздельные queue/mark/цепочки

### Этап 2 — Каталог и карточки
- CRUD catalog items
- CRUD sets/cards
- генерация lists/ipsets
- привязка стратегии к карточке

### Этап 3 — Автоподбор
- probe целей (HTTP/TLS/QUIC/DNS)
- перебор стратегий-кандидатов
- оценка результата, сохранение лучшей
- журнал проб

### Этап 4 — Watchdog/мониторинг/обновления
- watchdog loop
- health checks
- логирование/ротация
- обновление блобов/компонентов (источник + проверка + скачивание)

### Этап 5 — Полировка
- UX веб-морды
- импорт/экспорт
- тест на роутере (переключение с оригинала)

## Фактические решения и проверка (31.12.2026)

### Отличия от первоначального плана
- **Очередь и разметка.** NFQUEUE `301`; цепочки `nfqwsr_out/post/pre/nat`; mark processed `0x10000000/0x10000000`, exclude `0x80000000/0x80000000`. Политики Keenetic — младшие 28 бит (`/0x0fffffff`); оригинал занимает `0x20000000`/`0x40000000`. Пересечение mark'ов запрещено валидацией, `--fwmark` передаётся явно.
- **UID nfqws2.** `--uid=<uid>:<gid>` вычисляется в S60 (`busybox id`), owner-правила: POSTROUTING `--or-mark` для пакетов nfqws2, OUTPUT `--set-xmark 0x0/...` для снятия метки.
- **NAT.** `nfqwsr_nat` в таблице `nat` (MASQUERADE по `MARK_PROCESSED` для UDP) — SAS-подобное поведение оригинала для обратного трафика.
- **NDM-хук.** `101-nfqws-rework.sh` восстанавливает цепочки rework после перезагрузки netfilter, только если pidfile указывает на живой rework-nfqws2; оригинал обслуживают `100-nfqws2.sh` и `S51nfqws2`.
- **Watchdog оригинала.** `S99nfqws2-watchdog` перезапускает `S51nfqws2`, если нет `/opt/var/run/nfqws2.pid`, — поэтому S60 на время rework его гасит.
- **Автозапуск после перезагрузки роутера (31.12, вечер).** Порядок `rc.unslung`: `S51nfqws2` (оригинал) → `S60nfqws-rework` → `S61nfqws-rework-web` → `S99nfqws2-watchdog`. S99 стартует **после** S60, и его watchdog-цикл сразу видит отсутствие `/opt/var/run/nfqws2.pid` (оригинал остановлен нами) → поднимает S51; раньше Go-watchdog при активном оригинале отступал («активен оригинал»), и rework не поднимался до нажатия «Применить». Исправлено: `WatchdogCheck` при `service.enabled=true` не отступает перед оригиналом (считает «процесс rework не запущен (активен оригинал)» проблемой) и отдельно ловит «одновременно работают rework и оригинал»; в `main.go` через 15 с после старта демона выполняется bootstrap-проверка (self-heal). Откат на оригинал по-прежнему выставляет `service.enabled=false` — watchdog молчит. В S60 добавлены журнал `/opt/var/log/nfqws-rework/init.log` (start/stop/fail) и ретраи установки firewall (4×2 с) на случай ранней загрузки. Эмуляция «как после ребута» (S60 stop → S51+S99 start): watchdog сам вернул rework (`watchdog: restart ok (процесс rework не запущен (активен оригинал))`), S99 и оригинал остановлены, `nfqwsr`=19, `nfqws_`=0, `check_rules=0`. При откате менеджер сначала поднимает S51, затем возвращает S99. В S60 stop() watchdog не возобновляется (иначе гонка двух S51 и пустой pidfile).
- **Веб-доступ.** Бинарь по умолчанию слушает `127.0.0.1:9070`; S61 запускает с `--listen 0.0.0.0:9070` (LAN доступен и без Basic Auth). Basic Auth (`auth.password_hash` = sha256 hex) — по желанию, включается/выключается в UI. Принудительный уход на loopback при выключенном auth убран (раньше мешал локальному доступу без пароля).
- **Managed-каталоги.** `/opt/etc/nfqws-rework/lua` (только при наличии всего набора `zapret-lib/antidpi/auto.lua(.gz)`) и `blobs` (по имени файла) перекрывают оригинал; оригинал read-only.
- **Каталог сервисов (витрина, 31.12).** Встроенный каталог расширен до 77 сервисов (6 категорий: social/media/ai/developer/cloud/gaming, ~2500 доменов) и хранится в `internal/config/builtin_catalog.json` (`//go:embed`). UI вкладки «Каталог»: поиск, чипы категорий, сетка плиток с цветными инициалами, пометка «в карточке», одиночный выбор сервиса → селект стратегии → «Создать карточку» (id = id сервиса, при занятости `-<proto>[-N]`, name = `<name> (<PROTO>)`, catalog_ids=[id], protocols=[тип стратегии]). Мультивыбора нет. Форма карточки: источники из каталога — чипами, добавляются по одному из селекта (`+ Добавить источник`), можно убрать. Миграция `catalog.json` v1→v2 при загрузке: добавление недостающих встроенных, дополнение доменов/подсетей, нормализация групп video→media, messenger→social; пользовательские записи сохраняются. Деплинк вкладок по hash (`#catalog`, `#sets`).
- **Автоподбор.** TCP — HTTPS GET до 3 доменов карточки (проходит при `passed*2 > len(targets)`); QUIC — HTTP/3 (quic-go); UDP — отказ; карточки из `auto_pick.exclude_sets` пропускаются (ответ «автоподбор запрещён»). Кандидаты — все стратегии типа карточки (или список `auto_pick.candidates`), победитель — минимальная средняя задержка среди прошедших. Временный запуск — `runtime/autopick.args` через `ApplyCandidate`, затем `Restore`.
- **Обновления.** Текущая версия — `upstream.json`, а без него — из `nfqws2 --version`; recommended-ассет `zapret2-<tag>-openwrt-embedded.tar.gz`. В `sha256sum.txt` релиза `bol-van/zapret2` хеши **только бинарников** (`zapret2-<tag>/binaries/<os>/<tool>`), записей для архивов нет: хеш архива сверяется, если запись всё же есть, а основной контроль — sha256 извлечённого `binaries/<arch>/nfqws2`. При установке `.lua.gz` удаляется парный старый `.lua` (иначе nfqws2 подхватит старую версию). Бэкап managed-каталогов (`bin/`, `lua/`, `blobs/`) перед распаковкой; бинарь ставится tmp+rename, проверяется ELF и `--version`; конфиг переключается на managed-бинарь (`service.binary_path`), при повторном `apply` S60 добивает старый процесс по `--pidfile`.
- **`fastpath_workaround` (`auto|on|off`).** Штатный бинарь Keenetic понимает `--fastpath-workaround=auto`, официальный v1.0.9 с GitHub — нет (unrecognized option). В режиме `auto` поддержка определяется пробным `nfqws2 --dry-run --qnum=<N> --fastpath-workaround=auto`: поддерживается — флаг передаётся, нет — опускается. В тестах (без доступного бинаря) флаг не добавляется.
- **Защита от осиротевшего nfqws2 (S60 `kill_stragglers`).** При смене `binary_path` старый `stop()` не узнавал процесс (сравнение argv[0] с новым путём), pidfile терялся, старый процесс держал очередь 301, а новый падал `nfq_create_queue(): Operation not permitted`. Теперь `start()`/`stop()` S60 ищут живые nfqws2 с `--pidfile=$PIDFILE` в cmdline и добивают их, даже если pidfile потерян. Сирота 5720 и последующая ошибка EPERM были именно этим случаем; официальный бинарь v1.0.9 с `--uid` на свободной очереди открывает NFQUEUE без проблем (проверено на очереди 303).

### Живая проверка на роутере
- Сборка: `go build ./...`, `go vet ./...`, `go test ./...` — чисто (config, nfqws, storage, autopick, service, updater).
- `--switch rework`: rework PID/queue 301/правила на месте, оригинал и S99 остановлены; через 35 с дублей нет. `--switch original`: rework остановлен, S51 поднят, S99 возвращён, pidfile валиден, правила оригинала на месте; через 35 с дублей нет.
- NDM-хук (`table=mangle type=iptables`) пересоздал цепочки, `check_rules` = 0.
- Автоподбор `youtube-tcp`: 3 кандидата за 27 с; выбран `tcp-fake-multisplit-seqovl` (2/3 цели, 223 мс; `tcp-hostfakesplit` — 0/3), штатный запуск восстановлен.
- Автоподбор `youtube-quic` (31.12, живой): 3 кандидата за 28 с — `quic-fake-repeats5` 2/3 289 мс, `quic-fake-repeats11` 2/3 218 мс (выбран), `quic-drop` 0/3; штатный запуск восстановлен. Вручную возвращён `quic-fake-repeats5` — разница в одну пробу в пределах шума, а ранее он был выбран осознанно.
- Обновления: GitHub API доступен с роутера, `current=v1.0.9`, `latest=v1.0.9`, `update_available=false`. `POST /api/updates/apply` вживую: скачал `zapret2-v1.0.9-openwrt-embedded.tar.gz`, sha256 бинаря совпал, установил `bin/nfqws2`, 6 lua, 46 blobs, переключил `binary_path` на managed-бинарь (`/opt/etc/nfqws-rework/bin/nfqws2`). Повторный `POST /api/apply`: S60 добил старую инстанцию, поднял rework на v1.0.9 с managed lua/blobs (pid 21065), `check_rules=0`, YouTube 200 (~3.5 с).
- Замечание: Go-watchdog в ходе ручных тестов сам перезапустил rework и вернул штатный запуск — работает, но при ручных проверках возможна гонка (лечится остановкой S61).
- `runtime/web_credentials.txt` (chmod 600) создан на роутере.
- Каталог-витрина (31.12, вечер): деплой на роутер, миграция `catalog.json` → version 2 / 77 items (social 16, media 19, ai 6, developer 16, cloud 9, gaming 11), `telegram` сохранил 7 подсетей + 4 домена. Сквозной тест: карточка `twitch` из каталога → профиль `tcp` с 34 доменами, 0 предупреждений (тестовая карточка удалена). UI проверен скриншотами: витрина, чипы категорий, нижняя панель (селект стратегии + «Создать карточку»), вкладка «Карточки» (чипы источников + селект «выбрать из каталога»).
- Basic Auth: пользователь осознанно выключил его (локалка — лишний), из-за чего демон ушёл на `127.0.0.1:9070`. Принудительный уход на loopback при `auth.enabled=false` убран из main.go (listen задаёт S61 = `0.0.0.0:9070`); auth снова выключен, вебка доступна из LAN без пароля; в UI подтверждение «API будет доступен без пароля всем в локальной сети».
- Сеть под rework: `www.youtube.com` 200 (2.5–3.5 с), `google.com/generate_204` 204 (~130 мс).
- **Подтверждено пользователем вживую (31.12.2026)**: на POCO-X7-Pro YouTube без единого зависания, мгновенный старт всех роликов ленты. Эталонная конфигурация: managed `bin/nfqws2` v1.0.9 + managed `lua/` (6) и `blobs/` (46), `youtube-tcp` = `tcp-fake-multisplit-seqovl`, `youtube-quic` = `quic-fake-repeats5`, `udp-voice` = `udp-fake-discord-stun`; оригинал остановлен.
- Watchdog rework: `last_watchdog` обновляется, `none: все проверки пройдены`.
- Временный запрет автоподбора (31.12, вечер): `auto_pick.exclude_sets=["youtube-tcp"]` — `POST /api/autopick` для неё возвращает 400 «автоподбор запрещён для карточки "youtube-tcp" (auto_pick.exclude_sets)», в UI карточка помечена «подбор запрещён»; настройка редактируется на вкладке «Настройки». Снять запрет — убрать id из списка.

### Исследование стратегий (31.12, вечер)

**Методика.** Воспроизводимый тест видео: Edge headless + CDP (`yt_probe.mjs`): открыть `youtube.com/watch?v=…`, каждые 2 с снимать `video.currentTime`, `buffered`, `readyState`, `paused`; признак — `played`, `maxCt`, `bufMax`, `stalls`; `performance.getEntriesByType('resource')` → `nextHopProtocol` (`h3` = QUIC, `h2` = TCP-фолбэк). Прогон с `--disable-quic` = чистый TCP, без него = как браузер (QUIC+TCP). Эталон вне DPI: VPS (147.45.75.165) — 64-МБ range-загрузка googlevideo тормозит и там (7.35 МБ за 45 с, троттлинг YouTube), поэтому как метрику видео-стратегий длинные curl-загрузки не использовать.

**Доступные функции/флаги nfqws2 v1.0.9 (из managed lua + usage).** Функции: `fake`, `fakedsplit`, `fakeddisorder`, `multisplit`, `multidisorder`, `hostfakesplit`, `syndata`, `oob`, `rst`, `wsize`, `tcpseg`, `udplen`, `pktmod`, `http_methodeol/domcase/hostcase/unixeol`, `tls_client_hello_clone`. Fooling: `tcp_seq`, `tcp_ack`, `tcp_ts`, `tcp_md5`, `tcp_ts_up`, `tcp_nop_del`, `tcp_flags_set/unset`, `badsum`, `ip_ttl`, `ip_autottl=delta,min-max`. `tls_mod`: `rnd`, `rndsni`, `sni=`, `dupsid`, `padencap`. Профиль: `--out-range`/`--in-range` (`<n2` — только первый пакет), `--hostlist-auto*` (автоопределение блокировок), `--payload-disable`, `--reasm-disable`, `--ctrack-timeouts`, `--server`, `--template/--import/--cookie`.

**Результаты TCP на googlevideo (страница `www.youtube.com` всегда на `tcp-fake-multisplit-google`, тест `--disable-quic`):**
- работают: `tcp-fake-multisplit-google` (база, 3 видео — 0 залипаний, буфер 42–49 с), `tcp-multidisorder-google` (0 залипаний), `tcp-google-padencap` (0 залипаний), `tcp-google-autottl` (медленный старт);
- **не работают** (видео не стартует): `tcp-fake-multisplit-seqovl`, `tcp-fakedsplit-seqovl`, `tcp-fakeddisorder-seqovl`, `tcp-google-tlsblob`, `tcp-google-seq2`, `tcp-multisplit-only`, `tcp-hostfakesplit`.

**Результаты QUIC (CDP, `h3` в `nextHopProtocol`):** `quic-fake-repeats5` (`quic_initial`) h3=2; managed-блоб `quic_initial_www_google_com` r3 (h3=3) и r5 (h3=2) — рабочие альтернативы; r8 — частичный фолбэк (h3=1/h2=2); блоб `quic_initial_rr2---…_googlevideo` (с конкретного хоста) — QUIC не проходит (h3=0, браузер уходит на TCP).

**Выводы.** (1) HTTPS-проба автоподбора не ловит видео: `seqovl` выигрывал пробу (2/3, 360 мс), но на googlevideo TCP не запускает видео; `google` пробу делит, но видео везёт. Не давать автоподбору менять `youtube-tcp` без видео-проверки. (2) Разделение карточек web/video выгоды не дало (google работает для обоих) — возвращена объединённая `youtube-tcp` (yt-video+yt-web+yt-api). (3) Встроенные стратегии дополнены `tcp-multidisorder-google` и `tcp-google-padencap`; на роутере оставлены рабочие `quic-fake-googleblob5/3`, нерабочие кандидаты удалены. (4) Watchdog в 10:41:37Z реально поднял сервис; добавлен mutex на чтение статуса в `WatchdogCheck`, чтобы не ловить середину `restart` (срабатывал ложный рестарт).

## Критерий «готово»
Через веб-морду можно:
1. добавить сервис/сайт/IP из каталога или создать карточку вручную;
2. выбрать стратегию из списка, изменить или создать новую;
3. запустить автоподбор стратегии;
4. применить конфиг и запустить сервис;
5. видеть статус/логи/мониторинг;
6. включить watchdog;
7. проверить и скачать обновления компонентов/блобов.
При этом оригинальный `nfqws2` не изменён и запускается штатно после переключения обратно.
