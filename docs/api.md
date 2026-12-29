# API RuOpenRay UI

RuOpenRay UI имеет HTTP API под префиксом `/api`. Оно используется самой веб-панелью и может быть полезно внешним интеграциям: диагностическим утилитам, мониторингу, совместимости с B4, сценариям настройки роутера.

Интеграция локального API B4, управление сетами и отдельной очередью `direct-b4` описаны в [b4-integration.md](b4-integration.md).

Машинно-читаемая схема доступна прямо на роутере:

```text
GET /api/openapi.json
```

Проверить версию API и приложения можно без авторизации:

```text
GET /api/version
```

Ответ содержит `apiVersion`, `appVersion`, путь к OpenAPI и краткое описание авторизации.

## Авторизация

Пароль панели хранится в виде PBKDF2-SHA256 хеша (в `/etc/ruopenray-ui/auth.json` и UCI; при обновлении со старого plaintext-пароля в UCI выполняется автоматическая миграция). При необходимости панель можно перевести на встроенный HTTPS через UCI (`tls_enabled=1`, опционально `tls_cert`/`tls_key`) или переменные `RUOPENRAY_TLS_ENABLED=1`, `RUOPENRAY_TLS_CERT`, `RUOPENRAY_TLS_KEY` (при отсутствии сертификатов автоматически генерируется локальный ECDSA P-256 сертификат).

Для мониторинга через Prometheus или Home Assistant можно выпустить токен только для чтения. Проверить его статус можно через `GET /api/settings/readonly-token`. Чтобы создать или отозвать токен, отправьте `POST /api/settings/readonly-token` с телом `{"action":"generate"}` или `{"action":"revoke"}`.

- Для `GET` доступны `/api/auth/check`, `/api/status`, `/api/metrics`, `/api/health/history`, `/api/domain-monitor`, `/api/firewall/status`, `/api/firewall/map`, `/api/compat/status`, `/api/amnezia/status`, `/api/geo/status` и `/api/storage/report`.
- Для `POST` доступны `/api/mcp` и `/api/routing/explain`. При доступе только для чтения проверяется активная конфигурация. Передача поля `config` с черновиком в `/api/routing/explain` вернёт `403`. Инструмент MCP `explain_route` также отклонит черновик.
- В 0.7.7 с таким токеном панель возвращает сокращённые статусы интеграций и скрывает признак стандартного пароля в статусе, проверке авторизации и метриках.

Встроенный HTTPS/TLS управляется через `GET /api/settings/tls` и `POST /api/settings/tls` (`{"enabled":true|false}`, опционально `certPath` и `keyPath`) либо переменные `RUOPENRAY_TLS_ENABLED`, `RUOPENRAY_TLS_CERT`, `RUOPENRAY_TLS_KEY`.

Для снижения нагрузки на роутер при наблюдении в реальном времени доступны SSE-потоки `GET /api/events/logs` и `GET /api/events/domain-monitor` (`text/event-stream`).

## Production-возможности (v0.7.0)

- **Управление сессиями и Audit Log:**
  - `GET /api/auth/sessions` — список активных сессий (`remoteIp`, `userAgent`, `lastSeen`, `current`, `remember`; сырые токены не возвращаются).
  - `POST /api/auth/sessions/revoke-all` (`{"keepCurrent": true|false}`) — завершить все остальные сессии или выйти везде.
  - `GET /api/audit-log?limit=100` — кольцевой журнал административных действий (логины, смена пароля, применение конфигурации/firewall, бэкапы, failover-переключения).
  - В административной сессии `GET /api/status` (`app.defaultPassword`) и `GET /api/auth/check` (`defaultPassword`) показывают, используется ли стандартный пароль `admin`.
- **Шифрование секретов на диске:** пароли интеграций (`adguard.json`, `b4-api.json`), токены уведомлений (`notifications.json`) и полные URL подписок (`subscriptions.json`) шифруются с помощью AES-256-GCM (`enc:v1:...`). При запуске 0.7.7 панель переносит ранее открытые URL в зашифрованный формат. В списке подписок отображаются только схема и хост с портом, если он указан.
- **Портативный JSON-бэкап и миграция:**
  - `GET /api/backup/portable?includeSecrets=0|1` — выгрузка единого переносимого JSON-пакета (`ruopenray-portable-v1`); по умолчанию секреты скрываются.
  - `POST /api/backup/portable/preview` — валидация формата, `xray -test` и diff без записи на диск.
  - `POST /api/backup/portable/restore` — выборочное восстановление с pre-restore бэкапом и сохранением локальных секретов, если они были скрыты при экспорте.
- **Failover Watchdog и уведомления:**
  - `GET/POST /api/settings/failover` — опциональный автоконтроль активного узла подписки (`intervalSec`, `failThreshold`, `cooldownSec`, `targetTag`, `notifyLowDiskPct`).
  - `GET/POST /api/settings/notifications`, `POST /api/settings/notifications/test` — алерты в Telegram, ntfy или Generic Webhook с дедупликацией 10 мин.
  - Новые метрики в `GET /api/metrics`: `ruopenray_failover_switches_total`, `ruopenray_watchdog_consecutive_failures`, `ruopenray_ipv6_leak_risk`, `ruopenray_default_password`.
- **Контроль утечек IPv6:** `GET /api/status` (`ipv6`) и `GET /api/firewall/status` (`ipv6`) определяют глобальный IPv6 при активном IPv4 TPROXY; в `POST /api/firewall/apply` поддерживается опция `"ipv6Policy": "block-lan-ipv6"` для блокировки транзитного LAN IPv6.

API 0.2 добавляет `POST /api/logout`: токен отзывается на сервере, remember-сессия
остаётся отозванной после перезапуска. Обычная сессия действует до 12 часов,
remember — до 30 дней. Смена пароля делает прежние remember-токены недействительными.
После обновления со старой схемы подписи может потребоваться повторный вход.

Изменяющие операции сериализованы с CLI/cron на Linux. При занятой операции
возвращается 409 с `busy:true`; такой ответ не означает, что действие выполнено.
Некорректный JSON отклоняется до записи настроек.

Черновик загружается через `GET /api/config/draft`, который возвращает
`revision`, `activeConfig` и `activeRevision`. Сохранение и удаление требуют
`expectedRevision`; отсутствие — 428, устаревшая ревизия — 409. Для применения
конфигурации передавайте `expectedConfigRevision`, равный `activeRevision`.
Сбой применения сохраняет черновик; `ok:false` даже при HTTP 200 — отказ операции.
`POST /api/config/apply` требует объект `config`; пустой запрос и `config:null`
не перезапускают службу. Для явного перезапуска используйте `/api/service`.

Для изменения только списка правил доступно [горячее применение](hot-routing.md).
`POST /api/config/routing-api` с `{config:...}` возвращает подготовленный config
с локальным RoutingService, не записывая его и не перезапуская Xray. Активация
проходит через обычный черновик и `/config/apply`. В ответе применения поле
`restart.mode` равно `hot-routing` либо `restart`. На горячем пути
`restart.restarted:false`; этап `hot-routing` заменяет перезапуск. При отказе
предварительной проверки обычный путь содержит `hotRoutingReason`.

Для наблюдения за применением передайте в POST уникальный `operationId`
(1–96 ASCII букв, цифр, дефисов или подчёркиваний). Пока POST выполняется,
авторизованный `GET /api/config/apply-progress?operationId=...` возвращает
реальную стадию, монотонный `sequence` и историю `stages` со статусами
`pending`, `running`, `done`, `failed` или `skipped`. Стадии включают проверку,
резервную копию, запись, исходное состояние, перезапуск, готовность, проверку
работоспособности и откат. Прогресс доступен без ожидания блокировки записи.
Итоговый POST также содержит `operationId` и snapshot `progress`.

Наблюдение не заменяет итог POST: только его `ok:true` подтверждает применение.
Не повторяйте POST при сбое соединения. Повторный `operationId` возвращает
409 с `duplicate:true`, не запуская применение ещё раз. Неизвестный или уже
удалённый ID возвращает 404; хранятся до 16 операций, завершённые удаляются
через 30 минут или раньше при заполнении истории. После перезапуска панели
история очищается. Прогресс не содержит конфигурацию или технические логи.

Большинство ручек требуют входа в панель. Есть два способа:

1. Cookie `openray_session`, которую получает браузер после входа. Для изменяющих запросов (`POST`/`PUT`/`PATCH`/`DELETE`) с cookie-авторизацией дополнительно проверяются `Origin`/`Sec-Fetch-Site` (защита от cross-site CSRF) и заголовок `Content-Type: application/json` (кроме multipart-загрузок).
2. Bearer token из ответа `/api/login`.

Пример входа:

```sh
curl -s http://192.168.1.1:9090/api/login \
  -H 'Content-Type: application/json' \
  -d '{"password":"panel-password","remember":true}'
```

Пример запроса с токеном:

```sh
TOKEN='remember.v1....'
curl -s http://192.168.1.1:9090/api/status \
  -H "Authorization: Bearer $TOKEN"
```

Проверить текущую сессию:

```text
GET /api/auth/check
```

Если токен или cookie не приняты, API возвращает `401` и JSON вида:

```json
{
  "ok": false,
  "error": "..."
}
```

## Стабильность контракта

API пока разделен на два уровня.

**Стабильные для интеграций:**

- `GET /api/version`
- `GET /api/openapi.json`
- `POST /api/login`
- `POST /api/logout`
- `GET /api/auth/check`
- `GET /api/status`
- `GET /api/diagnostics`
- `GET /api/diagnostics/package`
- `GET /api/firewall/status`
- `GET /api/dns/diagnostics`
- `GET /api/dns/lan-upstream`
- `GET /api/domain-monitor`
- `POST /api/domain-monitor`
- `POST /api/diagnostics/domain-probe`
- `POST /api/diagnostics/dpi-probe`
- `POST /api/outbounds/check`
- `GET /api/subscriptions`
- `GET /api/profiles`

**Внутренние UI-ручки:**

Остальные endpoints тоже описаны в OpenAPI, но их payload может меняться вместе с интерфейсом. Перед использованием в стороннем инструменте лучше смотреть текущий `/api/openapi.json` на конкретной версии панели.

## Безопасность

Некоторые API меняют состояние роутера:

- `/api/config/apply`
- `/api/firewall/apply`
- `/api/firewall/disable`
- `/api/firewall/restore`
- `/api/dns/lan-upstream`
- `/api/service`
- `/api/app/update`
- `/api/core/update`
- `/api/geo/update`
- `/api/backup/restore`
- `/api/domain-monitor` (`POST`)
- `/api/server-mode/*` (`POST`), `/api/amnezia/*` (`POST`), `/api/compat/*` (`POST`), `/api/settings/*` (`POST`)

Для сторонних интеграций лучше начинать с read-only и диагностических ручек: `status`, `diagnostics`, `firewall/status`, `dns/diagnostics`, `GET /api/domain-monitor`, `outbounds/check`.

## Примеры

### Проверить, что RuOpenRay жив

```sh
curl -s http://192.168.1.1:9090/api/version
```

### Получить статус панели и совместимости

```sh
curl -s http://192.168.1.1:9090/api/status \
  -H "Authorization: Bearer $TOKEN"
```

В статусе есть сведения о Xray, ресурсах роутера, DNS, firewall и B4.

В Linux панель проверяет число открытых дескрипторов Xray каждые 15 секунд.
При достижении 75% лимита процесса в журнал попадает событие `xray-fd-warning`.
Если включены уведомления `degraded`, панель отправляет предупреждение.
Следующее событие возможно после снижения нагрузки ниже 70% или смены PID.

Для точечного исключения из TPROXY можно создать на роутере файл
`/etc/ruopenray-ui/p2p-dscp.json` в каталоге данных панели. Пример содержимого
`{"source":"192.168.1.9","mac":"02:00:00:00:00:01","dscp":17}`.
На отправителе заранее настройте маркировку нужных контейнеров до SNAT.
При применении правил панель добавит проверку IPv4, MAC и DSCP для исходящих
TCP и UDP. Порты назначения 53, 80, 443, 853, 8080, 8085, 8443 и 8888
сохраняют обычную маршрутизацию. Для остальных совпавших пакетов правило
сбрасывает DSCP и завершает обработку в цепочке перехвата. Маркировка
опирается на настройки хоста и не распознаёт протокол BitTorrent.
После удаления файла нужно повторно применить правила.

### Скачать диагностический архив

```sh
curl -L http://192.168.1.1:9090/api/diagnostics/package \
  -H "Authorization: Bearer $TOKEN" \
  -o ruopenray-diagnostics.tar.gz
```

Архив рассчитан на передачу в поддержку: чувствительные поля конфигурации обезличиваются.

### Проверить домен напрямую и через proxy

```sh
curl -s http://192.168.1.1:9090/api/diagnostics/domain-probe \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"domain":"example.com","tag":"proxy"}'
```

### Получить события доменного монитора

```sh
curl -s 'http://192.168.1.1:9090/api/domain-monitor?limit=200' \
  -H "Authorization: Bearer $TOKEN"
```

Запуск и остановка монитора:

```sh
curl -s http://192.168.1.1:9090/api/domain-monitor \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"action":"start"}'
```

```sh
curl -s http://192.168.1.1:9090/api/domain-monitor \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"action":"stop"}'
```

### Проверить proxy-сервер

```sh
curl -s http://192.168.1.1:9090/api/outbounds/check \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"tags":["proxy"],"url":"https://www.gstatic.com/generate_204"}'
```

`mode: "http"` проверяет запрос через Xray, `mode: "endpoint"` проверяет
доступность TCP-порта. `timeoutMs` задаёт таймаут отдельной попытки, а
`attempts` — число измерений. В результатах HTTP-режима `endpointOk`
показывает доступность порта, а `httpOk` подтверждает запрос через туннель.
При достижении общего таймаута ответ содержит `ok: false` и завершённые проверки в `results`.
Ручная проверка кандидата подписки принимает те же параметры в
`POST /api/subscriptions/check-candidate`. Автоподбор подписки проверяет трафик
через Xray перед переключением.

## Резервирование нескольких групп

В `POST /api/settings/failover` параметр `groups` включает управление
балансировщиками через локальный `RoutingService`. Пример для двух групп
с общими резервными выходами

```json
{
  "enabled": true,
  "intervalSec": 30,
  "failThreshold": 3,
  "groups": [
    {"balancerTag":"group-a","reserves":["backup-1","backup-2","backup-3"]},
    {"balancerTag":"group-b","reserves":["backup-1","backup-2","backup-3"]}
  ]
}
```

Фаворит определяется по единственному точному селектору балансировщика
`random` без `fallbackTag`. Допускается до восьми групп и до восьми
резервов в каждой. Порядок задаётся массивом `reserves`. После 300 секунд
успешных проверок фаворита панель снимает временное переназначение.
`GET /api/settings/failover` возвращает в `runtime.groups` состояние по
тегам групп, включая `active`, `favorite`, `favoriteOk`, `stableSec`,
`consecutiveFails`, `switchesTotal`, `checkedAt` и при ошибке `lastError`.

Для отдельной группы можно указать `detectInstability: true` (по умолчанию
выключено). Тогда на выход выполняется один запрос к `probeUrl` без повтора.
При пороге N переключение происходит при ошибке текущей проверки, если
за последние 2N−1 проверок накопилось N ошибок. При N=3 это три сбоя за
пять проверок. В `runtime.groups` значение `recentFails` отражает число
сбоев в этом окне, при отсутствии поля оно равно нулю. После отказа резерва
поиск начинается со следующего за ним и продолжается по кругу. При смене
выхода окно ошибок очищается. Проверки фаворита и пятиминутный таймер
возврата работают независимо от счётчика ошибок активного резерва.

Поле `fastJointFailure` в корне настроек по умолчанию выключено. Если
в одном цикле повторная проверка подтвердит отказ хотя бы двух разных
активных фаворитов, панель проверит резервы этих групп сразу, до достижения
`failThreshold`. Для стандартного адреса повторная проверка идёт через
Cloudflare, для пользовательского используется тот же URL. Если резерв
недоступен, текущий выход группы сохраняется.

При отсутствии поля `groups` в запросе сохраняется прежний список. Для
перехода в режим одной подписки отправьте `enabled: false` и `groups: []`,
затем укажите `targetTag` и включите контроль. Параметр `cooldownSec`
используется только в режиме одной подписки.

## Диагностика TLS и обслуживание

`POST /api/diagnostics/tls-stability` принимает HTTPS `target`, существующий
proxy-`tag`, `attempts` (по умолчанию 5), `timeoutMs` (4000) и
`compareFragment` (true). Проверяются отдельные новые соединения TLS 1.2/1.3:
прямое с роутера, выбранный выход и копия выхода без фрагментации, если она
обнаружена. Активный Xray и его настройки не меняются. Допускаются 1–10
запросов, таймаут 1–8 с и бюджет двух версий TLS до 40 с на вариант; общий
предел — 50 с. Одновременно выполняется одна такая проверка.

`ok:true` означает выполненный запуск диагностики, а не исправность всех
маршрутов. Смотрите `healthy`, `complete`, а в `results` — `variant`, `tls`,
`passed`, `total`, `requested`, `complete` и `samples`. В каждой попытке есть
проверенный HTTP status, число прочитанных байтов, `bodyComplete`, время и
категория ошибки (`dns`, `certificate`, `tls`, `timeout`, `transfer`, `http`,
`connection`). Чтение ограничено 1 МиБ; ответ большей длины отмечается как
частичный. HTTP 200 с оборванным телом считается ошибкой. Прямой запрос VM
может дополнительно перехватываться внешним шлюзом; это не независимый WAN-тест.

Для AdGuard `GET /api/dns/adguard` дополнен полями `filterLists`,
`filterIntervalHours`, `filtersError` и `filterCatalog`. Через
`POST /api/dns/adguard` доступны действия:

| action | Дополнительные поля | Действие |
| --- | --- | --- |
| `filter-add` | `name`, `url` | Добавить и включить HTTPS blocklist |
| `filter-set` | `url`, `enabled` | Переключить существующий blocklist |
| `filter-remove` | `url` | Удалить выбранный blocklist |
| `filter-refresh` | — | Обновить все blocklists |

Исключения, allowlists и DNS при этих действиях сохраняются. Запись не
повторяется автоматически после таймаута; сначала заново прочитайте статус.

Полная резервная копия, проверка манифеста, скачивание и восстановление через
`/api/backup/full*` описаны в [backup-restore.md](backup-restore.md).

## Карта nftables (пробная версия)

Авторизованный `GET /api/firewall/map` возвращает снимок действующего ruleset.
Подробности интерфейса и ограничения описаны в [firewall-map.md](firewall-map.md).
Контракт этой пробной ручки может уточняться.

Ответ содержит `ok`, `available`, `backend`, `capturedAt`, число таблиц,
правил, именованных наборов и flowtable, а также массив `chains`. У цепочки
есть непрозрачный `id`, `family`, `table`, `name`, необязательные `type`, `hook`,
`policy`, числовой `priority` (или `null`) и упорядоченный массив `rules`.
Правило содержит `handle`, `expr`, необязательный `comment`, счётчики
`packets` и `bytes` строками без потери точности uint64 и переходы `targets`.
У перехода есть `kind` (`jump`/`goto`), `name`, `id` и `exists`.
Отсутствие счётчика отличается от нуля.

Запрос выполняет только `nft -j -a -t -n -y list ruleset`: содержимое
именованных наборов не загружается. Кеш — 3 секунды, лимит чтения — 6 секунд
и 8 МиБ, максимум 2048 цепочек, 16384 правила и 128 КиБ на выражения правила.
При недоступном nft/JSON, ошибке разбора или превышении лимитов возвращается
`ok:false` с `error`; частичная или выдуманная карта не строится.
Другие HTTP-методы возвращают 405. Ручка не ждёт блокировку изменения
конфигурации и не меняет firewall, маршруты или службы.

## Интеграция с B4

RuOpenRay сам показывает базовые сведения о B4 в `/api/status` и `/api/diagnostics`. Для read-only интеграций обычно достаточно:

```text
GET /api/status
GET /api/diagnostics
GET /api/firewall/status
GET /api/dns/diagnostics
```

Если внешний инструмент хочет переключать владельца перехвата, он должен делать это явно и осторожно:

1. Сначала читать `firewall/status` и `diagnostics`.
2. Предупреждать пользователя, если активен B4 или найдены чужие NFQUEUE/DNS/firewall правила.
3. Использовать `/api/compat/stop-ruopenray`, если нужно остановить режим RuOpenRay, не удаляя сторонние сервисы.
4. Не удалять nftables-таблицы и route table сторонних проектов.

## Версионирование

Поле `apiVersion` в `/api/version` относится к контракту API, а `appVersion` — к версии бинарника панели.

Пока `apiVersion` имеет формат `0.x`, это означает: стабильные read-only ручки уже пригодны для интеграций, но payload внутренних UI-действий может уточняться.

## Проверка совместимости черновика

При проверке `POST /api/config/test` возвращает `coreChanges`, если для установленной версии Xray нужно преобразовать выходы. У каждого элемента есть `index` (позиция с нуля в исходном списке), `tag` и `message`. Если запрос содержит объект `config` и `prepareMigration: true`, после успешной проверки с изменениями ответ содержит также преобразованный `config`. Запрос не записывает активный конфиг и не перезапускает сервис. Ответ может содержать секреты из отправленного конфигурационного файла.

## Проверки после изменения и самообновления

`POST /api/service`, apply, подписки и обновление ядра возвращают результаты
`readiness`/`health`: стабильность процесса и сравнение DNS/HTTPS/VPN с исходным
состоянием. `health.state=inconclusive` означает неполную проверку, в том числе
исходную недоступность или возможный общий сбой WAN. Это не подтверждение работы LAN.

DNS проверяется положительным ответом и случайным именем вне кеша; корректный
NXDOMAIN тоже подтверждает ответ резолвера. Для рабочего трафика выбирается
фактический локальный HTTP/SOCKS listener без пароля. Из VPN проверяются до четырёх
используемых выходов, включая selector/fallback балансировщиков; превышение
лимита отражается в `uncheckedVPN`. Отсутствие подходящего listener или проверка
транспортов по отдельности не доказывают правильность всех правил маршрутизации.

`POST /api/app/update` возвращает `state=pending`: новый binary установлен,
независимый watchdog ещё проверяет перезапуск. Окончательный результат доступен
в авторизованном `GET /api/app/update-status`: `healthy`, `rolled_back` с
`rollbackOK`, `rollback_failed` или `superseded`. До завершения проверки нельзя
считать обновление подтверждённым. Backup обязателен до подтверждения здоровья.
