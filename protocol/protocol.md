# Senator Connect — протокол v1

Статус: черновик v1 (29.12.2026). Общий документ для Go-агента и Android-клиента.
Изменения протокола согласуются между agent- и android-субагентами и сопровождаются
обновлением `protocol/testdata/vectors.json`.

## 1. Транспорт и конверт

- Транспорт: WSS (TLS 1.2/1.3) на LAN-адресе агента, порт по умолчанию `8787`,
  единственный WebSocket-эндпоинт `/ws`. Наружу порт не публикуется: снаружи доступ
  только через WireGuard в домашнюю сеть.
- Кадры — текстовые WebSocket-сообщения с JSON в UTF-8. Один кадр — один JSON-объект.
- Максимальный размер входящего кадра — **64 КБ (65536 байт)**; превышение →
  `error` (`bad_request`) и закрытие соединения.
- Конверт:

```json
{"v":1,"type":"<тип>","id":"<коррелятор клиента>","payload":{}}
```

| Поле | Тип | Обязательно | Смысл |
|---|---|---|---|
| `v` | number | да | Версия протокола, сейчас всегда `1`. Иное значение → `error` `bad_request`. |
| `type` | string | да | Тип кадра (см. ниже). Неизвестный тип → `error` `bad_request` (для неавторизованных — `unauthorized`). |
| `id` | string | нет | Коррелятор запроса клиента; ответ несёт тот же `id`. У push-кадров без запроса может отсутствовать. |
| `payload` | object | да | Тело кадра; для кадров без полей — `{}`. |

Все входящие кадры валидируются по типу, обязательным полям и размерам. Битый JSON,
неверные типы полей, отсутствие обязательных полей → `error` с кодом `bad_request`.

## 2. Криптография и канонизация подписи

- У агента постоянный Ed25519 identity-ключ (`agent.key`, 32 байта seed, права `0600`).
  При `init` из него создаётся self-signed X.509-сертификат (SAN: hostname агента,
  LAN-IP; срок 10 лет), которым закрывается TLS. Ключ и сертификат не покидают машину
  агента и никогда не попадают в git.
- Клиент (телефон) на каждую привязку генерирует собственную Ed25519-пару
  (`net.i2p.crypto:eddsa`). Приватный seed хранится только зашифрованным (AES-256-GCM
  через Android Keystore) и в логи/бэкапы не попадает.
- Открытые ключи в JSON передаются как hex в нижнем регистре: 32 байта → 64 hex-символа.
- Подписывается не JSON-кадр, а явная байтовая строка (UTF-8, без завершающего `\n`):

```text
senator-connect-v1\n<domain>\n<hex(client_pub)>\n<hex(server_pub)>\n<client_nonce>\n<server_nonce>
```

  Здесь `\n` — один байт перевода строки (0x0A), `<domain>` — `pair` или `auth`,
  nonce — 32 случайных байта в hex (64 hex-символа; принимаются строки 16–128 символов
  из `[0-9a-f]`). Ed25519 подписывает сырые байты этой строки, `sig` в JSON — hex
  подписи (64 байта → 128 hex-символов).

- `proof` при привязке — HMAC-SHA256 в hex (64 символа):

```text
proof = HMAC-SHA256(key = ASCII(code), msg = UTF-8(строка выше с domain=pair))
```

  Код нормализуется к верхнему регистру; ключ HMAC — ровно 12 ASCII-символов кода.

## 3. Привязка (pairing)

Выполняется один раз на устройство до появления доверия. На агенте `senator-agent pair`
печатает одноразовый код из 12 символов Crockford Base32 (алфавит `0123456789ABCDEFGHJKMNPQRSTVWXYZ`,
≈60 бит), TTL 5 минут. Агент хранит в памяти только SHA-256 кода, разрешает одну
успешную привязку и не более 5 попыток на код; код умирает по TTL или после успеха.

TLS на этом шаге без pinning (TOFU-исключение только для `pair_*`).

1. **C→S `pair_begin`**
   `{"code":"7K3M9Q2X4B8D","client_pub":"<64 hex>","client_name":"<1..64 симв.>","client_nonce":"<64 hex>"}`
2. **S→C `pair_challenge`**
   `{"server_pub":"<64 hex>","server_nonce":"<64 hex>","proof":"<64 hex>","cert_sha256":"<64 hex>"}`
   Сервер проверяет код constant-time с учётом rate-limit, генерирует `server_nonce`,
   считает `proof` и `cert_sha256` = SHA-256 DER своего сертификата. Клиент пересчитывает
   `proof` с кодом: это доказывает, что сервер знает код, и связывает `client_pub` с
   `server_pub` (MITM без кода не подделает, подмена `client_pub` ломает `proof`).
3. **C→S `pair_finish`**
   `{"sig":"<128 hex>"}` — подпись Ed25519 ключом клиента строки с `domain=pair`.
4. Сервер проверяет подпись, атомарно дописывает `{"pub","name","added_at"}` в
   `clients.json` (tmp + rename, `0600`, бэкап `.bak`) и отвечает
   **S→C `pair_ok`** `{"server_pub":"...","server_name":"...","cert_sha256":"...","paired_at":1767000000}`.
5. Клиент сохраняет профиль: слот (`server`/`laptop`), адрес/порт, имя, `server_pub`,
   `cert_sha256`, `client_pub`, приватный seed, `paired_at`. Код больше не действует.

Ошибки привязки (кадр `error` с тем же `id`): `pair_invalid_code`, `pair_expired`,
`pair_too_many_attempts`, `pair_bad_signature`. После `pair_ok` или исчерпания попыток
код уничтожается.

## 4. Обычное подключение (TLS + pinning + Ed25519)

1. **TLS с pinning.** Клиент сверяет SHA-256 DER сертификата (или SPKI) с сохранённым
   `cert_sha256` через собственный TrustManager; hostname-верификация отключена осознанно
   (LAN-IP/имя меняются, аутентификация — по pin + подписи). Несовпадение →
   `SSLHandshakeException`, соединение не устанавливается.
2. **C→S `hello`** `{"client_pub":"<64 hex>","client_nonce":"<64 hex>"}`.
3. Сервер проверяет, что `client_pub` есть в `clients.json`. Иначе — `error`
   `unauthorized` и закрытие. Иначе **S→C `challenge`**
   `{"server_pub":"<64 hex>","server_nonce":"<64 hex>","sig":"<128 hex>"}`,
   где `sig = Ed25519(server, строка с domain=auth)`.
4. Клиент проверяет `server_pub == сохранённый`, проверяет `sig`; затем
   **C→S `auth`** `{"sig":"<128 hex>"}` — подпись Ed25519 клиента той же строки
   с `domain=auth`.
5. Сервер проверяет подпись и помечает соединение аутентифицированным:
   **S→C `auth_ok`**
   `{"agent_version":"0.1.0","hostname":"linux-host","actions":["reboot","shutdown","sleep"]}`.

Лимиты: одна попытка `auth` на соединение (повтор → `error` `unauthorized` и закрытие),
`challenge` живёт 30 с, таймаут хендшейка 10 с, до 8 одновременных соединений. Любой
неавторизованный кадр, кроме `hello`, `auth`, `pair_*`, → `error` `unauthorized`.

## 5. Кадры после аутентификации

### 5.1. Проверка связи

- `ping` `{}` → `pong` `{"t":1767000001}` (`t` — Unix-время сервера в секундах).
- Дополнительно WebSocket ping-фреймы каждые 20 с; соединение без ответа/активности
  дольше 45 с разрывается.

### 5.2. Метрики

`metrics_request` `{}` → `metrics`:

```json
{"ts":1767000000,"hostname":"linux-host","os":"Debian GNU/Linux 13","kernel":"6.12.0-1-amd64","arch":"amd64",
 "uptime_sec":123456,
 "cpu":{"percent":12.5,"load1":0.42,"load5":0.38,"load15":0.31,"cores":4},
 "memory":{"total":16777216000,"used":8000000000,"available":7000000000,"swap_total":0,"swap_used":0},
 "disk":{"path":"/","total":500000000000,"used":210000000000,"percent":42.0},
 "network":{"rx_bps":1200.5,"tx_bps":340.2,"interfaces":[{"name":"enp0s25","rx_bytes":1,"tx_bytes":2}]},
 "temp_cpu_c":41.0,
 "gpu":{"name":"...","temp_c":50.0,"util_percent":3.0},
 "power":{"reboot":true,"shutdown":true,"sleep":true}}
```

Отсутствующие датчики — `null` или поле опущено (GPU, температура). Клиент опрашивает
метрики раз в 2 с, пока секция устройства раскрыта и экран виден; в фоне опрос
останавливается, WS держится или переподключается при возврате.

### 5.3. Консоль / exec

`exec` `{"request_id":"...","command":"uptime","timeout_ms":15000,"max_output_bytes":65536}`
→ `exec_result`:

```json
{"request_id":"...","exit_code":0,"stdout":"...","stderr":"","truncated":false,
 "timed_out":false,"duration_ms":12}
```

Лимиты сервера:

| Параметр | Лимит | По умолчанию |
|---|---|---|
| `command` | непустая строка ≤ 4096 символов | — |
| `timeout_ms` | 100–60000 | 15000 |
| `max_output_bytes` | 1–262144 | 65536 |

Нарушение лимитов или пустая команда → `error` `bad_request`. Таймаут → процесс
убивается своей группой (`SIGKILL`), `timed_out:true`, `exit_code:-1`. Вывод
(stdout + stderr суммарно) обрезается по лимиту с `truncated:true`. Если запуск
невозможен (консоль отключена в конфиге, нет прав) → `error` `exec_denied` или
`exec_failed`.

### 5.4. Питание

`power` `{"request_id":"...","action":"reboot"}` (`reboot` | `shutdown` | `sleep`) →
`power_ack` `{"request_id":"...","action":"sleep"}` сразу, затем примерно через 1.5 с
вызывается root-helper (чтобы ACK успел уйти). При отказе (действие не разрешено
конфигом или helper вернул ошибку) → `error` с `request_id` и кодом
`power_denied` / `power_failed`. После успешного ACK соединение обычно рвётся системой.

### 5.5. Ошибки

`error` `{"request_id":"...","code":"bad_request","message":"..."}`; `request_id`
и `id` необязательны, `message` — короткий текст без секретов и путей.

| Код | Когда |
|---|---|
| `bad_request` | битый кадр, неверные поля, превышение лимитов, неизвестный тип |
| `unauthorized` | незнакомый клиент, неверная подпись, действие до `auth`, повтор `auth` |
| `unsupported_action` | неизвестное действие `power` |
| `exec_denied` | консоль запрещена конфигом (`exec_enabled=false`) |
| `exec_failed` | не удалось запустить процесс |
| `power_denied` | действие запрещено конфигом (`allow_power`) |
| `power_failed` | helper вернул ошибку/таймаут |
| `internal` | внутренняя ошибка агента |
| `pair_invalid_code` | неверный код привязки |
| `pair_expired` | TTL кода истёк |
| `pair_too_many_attempts` | превышено 5 попыток на код |
| `pair_bad_signature` | неверная подпись `pair_finish` |

## 6. Сводка лимитов

- Кадр: ≤ 64 КБ. Соединений: ≤ 8. Хендшейк: ≤ 10 с. `challenge`: ≤ 30 с.
- Привязка: код 12 символов Crockford Base32, TTL 5 мин, ≤ 5 попыток, 1 успех.
- `exec`: команда ≤ 4096 симв., таймаут 100–60000 мс, вывод ≤ 262144 байт.
- WebSocket ping каждые 20 с, разрыв мёртвого соединения через 45 с.
- Опрос метрик клиентом: раз в 2 с, только на переднем плане при раскрытой секции.

## 7. Тест-векторы

`protocol/testdata/vectors.json` — общие векторы для Go- и Android JVM-тестов:

- `keys.client`, `keys.server` — тестовые детерминированные Ed25519-пары
  (`seed_hex`, `pub_hex`); это НЕ секреты, ключи агента/пользователя не используются.
- `pair` — код, nonce, каноническая строка, `proof_hex` и `client_signature_hex`.
- `auth` — nonce, каноническая строка, подписи сервера и клиента.
- `cert_sha256_example` — пример хеша сертификата (вычислен из тестовой строки).
- `frames` — примеры JSON-кадров всех типов v1.

Go-тесты читают файл из `../protocol/testdata/vectors.json`; Android JVM-тесты
подключают его как test resource или копируют Gradle-таском.
