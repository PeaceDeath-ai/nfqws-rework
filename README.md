# nfqws-rework

Отдельный сервис управления `nfqws2` для Keenetic/Entware (aarch64, single-binary Go + встроенная веб-морда).

- Не изменяет оригинальный `S51nfqws2` и `/opt/etc/nfqws2/*`: бинарь `nfqws2`, Lua и блобы используются read-only.
- Собственные ресурсы: конфиг/каталог/карточки/стратегии, списки, логи, NFQUEUE `301`, iptables-цепочки `nfqwsr_*`, mark `0x10000000/0x10000000` (processed) и `0x80000000/0x80000000` (exclude).
- Одновременно активен только один сервис: перед стартом rework оригинал и его watchdog (`S99nfqws2-watchdog`) приостанавливаются; при откате оригинал поднимается и watchdog возвращается.
- Общий обход по классам трафика: карточка = одна стратегия (`tcp`/`quic`/`udp`), цели из каталога и/или вручную; пустые цели = весь трафик класса.

## Возможности

- **Веб-морда** (`http://<роутер>:9070/`): статус, карточки, каталог, стратегии, логи, бэкапы, автоподбор, обновления. Вкладки доступны по hash (`#catalog`, `#sets`, …).
- **Каталог сервисов** — витрина-плитки: поиск, категории (Соцсети 16, Медиа 19, AI 6, Разработка 16, Облако 9, Игры 11 — 77 встроенных сервисов, ~2500 доменов), иконки-инициалы с цветом категории, пометка «в карточке». Выбор сервиса одиночный: выбрал → стратегия → «Создать карточку». Источники карточки в форме набираются по одному (чипы + «+ Добавить источник»). Свой сайт добавляется через «+ Свой сайт», редактирование/удаление — кнопками на плитке. Встроенный каталог хранится в `internal/config/builtin_catalog.json` (version 2); при загрузке `catalog.json` старой версии выполняется мягкая миграция: добавляются недостающие встроенные сервисы, дополняются домены/подсети, пользовательские записи не трогаются.
  - По умолчанию бинарь слушает `127.0.0.1:9070`; init-скрипт `S61nfqws-rework-web` запускает его с `--listen 0.0.0.0:9070`, поэтому веб-интерфейс доступен из LAN и при выключенном Basic Auth.
  - Basic Auth (`auth.enabled`, пароль хранится как SHA-256 hex) — по желанию: для локальной сети его можно не включать.
- **Стратегии (встроенные, 31.12.2026)**: TCP `tcp-fake-multisplit-google` (рабочая для googlevideo), `tcp-multidisorder-google` и `tcp-google-padencap` (проверены на видео: 0 залипаний), `tcp-fake-multisplit-seqovl` / `tcp-hostfakesplit` (на googlevideo TCP видео не стартует — для видео не использовать); QUIC `quic-fake-repeats5/repeats11`, `quic-drop`, `udp-fake-discord-stun`. Методика проверки видео — см. `PLAN.md` («Исследование стратегий»).
- **Автоподбор** (`POST /api/autopick`): перебор стратегий нужного типа для карточки, HTTPS-проба (TCP) или HTTP/3 (QUIC) по до 3 доменам, карточки из `auto_pick.exclude_sets` автоподбор не трогает (временный запрет: ответ «автоподбор запрещён для карточки»); выбор лучшей по задержке (строгое большинство целей), временный запуск через `runtime/autopick.args`, восстановление штатного состояния, запись победителя в `sets.json` и истории в `autopick.json` (20 прогонов). Только при активном rework и без `strategy_override`; для `udp` не поддерживается.
- **Watchdog**: фоновая проверка процесса, цепочек/правил (`check_rules`) и опционально связности; перезапуск с cooldown, история в `last_watchdog`. При `service.enabled=true` watchdog восстанавливает rework и тогда, когда его подменил оригинал (в т.ч. после загрузки роутера: `S99nfqws2-watchdog` стартует после S60 и поднимает S51); при активном rework ловит «оба сразу». Дополнительно через 15 с после старта веб-демона выполняется bootstrap-проверка (self-heal).
- **Обновления** (`POST /api/updates/check|apply`): GitHub releases `bol-van/zapret2`, ассет `zapret2-<tag>-openwrt-embedded.tar.gz` + `sha256sum.txt`. В `sha256sum.txt` хеши только бинарников (`binaries/<os>/<tool>`), поэтому основной контроль — sha256 извлечённого `binaries/<arch>/nfqws2` (хеш архива сверяется, если запись есть). Бэкап managed-каталогов (`bin/`, `lua/`, `blobs/`), распаковка бинаря через tmp+rename с проверкой ELF и `--version`, обновление managed `lua/` и `blobs/`; конфиг переключается на managed-бинарь. Применение — после нажатия «Применить».
- **Совместимость бинарей** (`service.fastpath_workaround`: `auto|on|off`, по умолчанию `auto`): `--fastpath-workaround=auto` передаётся, только если бинарь его принимает (проверка `nfqws2 --dry-run`). Штатный бинарь Keenetic флаг знает, официальный v1.0.9 с GitHub — нет.
- **Устойчивость к сиротам**: S60 ищет и добивает живые `nfqws2` с нашим `--pidfile`, даже если pidfile потерян (иначе старый процесс держит очередь 301 и новый падает `nfq_create_queue(): Operation not permitted`).
- **Логи/мониторинг**: журнал приложения с ротацией, хвост `nfqws2` debug-лога, статус/счётчики, бэкапы конфигов (`backups/`, ротация 20 на файл).

## Файлы на роутере

```
/opt/etc/nfqws-rework/
  bin/nfqws-rework            Go-демон
  config.json, catalog.json, sets.json, strategies.json
  lists/                      сгенерированные hostlist/ipset
  runtime/                    nfqws2.args, autopick.args, service.env, state.json, upstream.json
  backups/                    бэкапы JSON и managed-каталогов
  staging/                    загрузки обновлений
/opt/etc/init.d/S60nfqws-rework       start/stop/restart/status/check_rules/firewall_*
/opt/etc/init.d/S61nfqws-rework-web   веб-демон (S61 запускается после S60)
/opt/etc/ndm/netfilter.d/101-nfqws-rework.sh  NDM-хук: восстановление цепочек rework после перезагрузки netfilter
/opt/var/run/nfqws-rework.pid, nfqws-rework-web.pid
/opt/var/log/nfqws-rework/{app.log,web.log,debug.log}
```

## Сборка

```powershell
powershell -ExecutionPolicy Bypass -File scripts\build.ps1   # linux/arm64, -ldflags -X main.version=...
```

или

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w -X main.version=dev" -o dist/nfqws-rework-linux-arm64 ./cmd/nfqws-rework
```

## Деплой и переключение

```powershell
# залить бинарь и init-скрипты, перезапустить веб (сервис не переключает)
powershell -ExecutionPolicy Bypass -File scripts\deploy.ps1

# переключение (одно из двух, вручную или через веб-морду /api/switch)
ssh root@192.168.1.1 -p 222 /opt/etc/nfqws-rework/bin/nfqws-rework --data-dir /opt/etc/nfqws-rework --switch rework
ssh root@192.168.1.1 -p 222 /opt/etc/nfqws-rework/bin/nfqws-rework --data-dir /opt/etc/nfqws-rework --switch original
```

Аварийный откат без демона: `/opt/etc/init.d/S60nfqws-rework stop`, затем `/opt/etc/init.d/S51nfqws2 start` и `/opt/etc/init.d/S99nfqws2-watchdog start`.

## CLI

- `--version` — версия сборки.
- `--listen`, `--data-dir`, `--simulate` (runtime-файлы пишутся, init-скрипт не вызывается).
- `--apply-once` — собрать конфиг, применить и выйти.
- `--switch rework|original` — переключение активного обработчика.

## Документы

- [PLAN.md](PLAN.md) — план, критерии готовности и фактические решения.
