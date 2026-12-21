# Trip Service

Сервис поездок и координат с HTTP и gRPC API, публикацией событий и обработкой
команд Kafka. Данные хранятся в PostgreSQL, контракты — в `contracts/`.

## Требования

- Go версии из `go.mod`;
- `tripgoctl`;
- учебное окружение лабораторной 5: PostgreSQL, observability, Push Service и Redpanda;
- `protoc` для генерации protobuf-кода (`brew install protobuf`).

Если `tripgoctl` установлен в `~/.local/bin`, добавьте каталог в `PATH`:

```bash
export PATH="$HOME/.local/bin:$PATH"
```

## Запуск

Поднять учебное окружение и получить локальный `.env`:

```bash
tripgoctl cluster start
tripgoctl environment start
tripgoctl connect
```

Применить миграции и запустить сервис:

```bash
make migrate
make run
```

Проверить состояние миграций или откатить последнюю миграцию:

```bash
make migrate-status
make migrate-down
```

Перегенерировать HTTP-контракт, protobuf-серверы и клиенты, gomock-моки:

```bash
make generate
```

Плагины `protoc-gen-go` и `protoc-gen-go-grpc` закреплены как Go tools в `go.mod`;
Makefile передаёт их пути в `protoc`. Сгенерированные файлы коммитятся и вручную не редактируются.

## Переменные окружения

| Переменная | Назначение | Пример |
|---|---|---|
| `HTTP_ADDR` | адрес HTTP-сервера | `:8080` |
| `LOG_LEVEL` | уровень логирования | `info` |
| `SHUTDOWN_TIMEOUT` | максимальное время graceful shutdown | `10s` |
| `DATABASE_URL` | строка подключения к PostgreSQL | `postgres://...` |
| `DATABASE_MAX_CONNS` | максимальный размер пула | `10` |
| `DATABASE_MIN_CONNS` | минимальный размер пула | `2` |
| `DATABASE_MAX_CONN_LIFETIME` | максимальное время жизни соединения | `30m` |
| `DATABASE_CONNECT_TIMEOUT` | таймаут подключения и стартового `Ping` | `5s` |
| `DATABASE_QUERY_TIMEOUT` | таймаут одного запроса к БД | `3s` |
| `HTTP_READ_TIMEOUT` | таймаут чтения HTTP-запроса | `5s` |
| `HTTP_READ_HEADER_TIMEOUT` | таймаут чтения HTTP-заголовков | `2s` |
| `HTTP_WRITE_TIMEOUT` | таймаут записи HTTP-ответа | `10s` |
| `HTTP_IDLE_TIMEOUT` | таймаут keep-alive соединения | `60s` |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | адрес коллектора из `.env` | `http://localhost:22318` |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | протокол экспорта | `http/protobuf` или `grpc` |
| `OTEL_TRACES_SAMPLER` | стратегия сэмплирования OTel SDK | `parentbased_always_on` |
| `OTEL_RESOURCE_ATTRIBUTES` | атрибуты ресурса | `service.namespace=tripgo,deployment.environment=local` |

Пример значений находится в `.env.example`. Локальный `.env` создаётся
`tripgoctl` и не коммитится.

## HTTP API

| Метод | Путь | Назначение |
|---|---|---|
| `POST` | `/api/v1/trips` | создать поездку |
| `GET` | `/api/v1/trips/{tripId}` | получить поездку |
| `POST` | `/api/v1/trips/{tripId}/finish` | завершить поездку |
| `GET` | `/health` | проверить, что процесс работает |
| `GET` | `/ready` | проверить доступность PostgreSQL |
| `POST` | `/api/v1/trips/{tripId}/positions` | сохранить координату |
| `GET` | `/api/v1/trips/{tripId}/positions` | получить маршрут |

Ошибки бизнес-ручек возвращаются в формате `application/problem+json`.

## Решения

### Уровень изоляции транзакций

Используется стандартный для PostgreSQL уровень `READ COMMITTED`. Для создания
поездки согласованность обеспечивает уникальный частичный индекс, а для
завершения - условие `status = 'active'` непосредственно в атомарном `UPDATE`.
Более строгий уровень изоляции для этих операций не нужен и увеличил бы число
конфликтов транзакций.

### Менеджер транзакций

`TxManager.Do` открывает транзакцию и сохраняет `pgx.Tx` в `context.Context`.
Репозиторий выбирает исполнителя запроса из контекста: внутри `Do` это
транзакция, снаружи - `pgxpool.Pool`. Поэтому прикладной сервис не зависит от
`pgx` и не передаёт транзакцию параметром в каждый метод.

При успешном завершении функции выполняется `COMMIT`. При ошибке или панике
выполняется `ROLLBACK`; паника после этого пробрасывается дальше. Вложенный
вызов `Do` видит уже открытую транзакцию в контексте и переиспользует её.

Создание поездки и запись начального статуса выполняются в одном `Do`.
Завершение поездки и запись перехода `active → completed` также атомарны.
Начало транзакции, каждый SQL-запрос, commit и rollback ограничены
`DATABASE_QUERY_TIMEOUT`. Rollback использует отдельный контекст очистки,
который не отменяется вместе с запросом.

### Одна активная поездка на водителя

Ограничение реализовано частичным уникальным индексом
`trips_one_active_per_driver_idx` по `driver_id` для строк со статусом
`active`. PostgreSQL сохраняет правило и при конкурентных запросах. Ошибка
уникальности с кодом `23505` и именем этого индекса преобразуется в доменную
ошибку `driver_busy`, а HTTP-слой возвращает `409`.

### Конкурентное завершение

Usecase читает поездку через `SELECT ... FOR UPDATE` внутри транзакции и вызывает
доменный `Trip.Finish`. Второй конкурентный запрос ждёт блокировку и после
commit первого видит `completed`. Репозиторий дополнительно сохраняет условие
`status = 'active'` в `UPDATE`, поэтому повторное обновление не перезапишет время.

## Архитектура

```text
HTTP ─┐
gRPC ─┼→ usecase → domain/model
Kafka ┘     ↓
       repository → infra/postgres

finish → PostgreSQL (поездка + outbox) → фоновый publisher → Kafka
worker → gateway/push → gRPC Push Service

container → конкретные реализации всех зависимостей
```

- `cmd/trip-service` читает конфигурацию, создаёт контейнер и запускает сервис.
- `internal/container` — единственная точка сборки зависимостей и жизненного цикла.
- `internal/domain/trip` содержит статусы, переход `Finish`, валидацию и ошибки.
- `internal/model` задаёт типы, передаваемые между слоями, через алиасы доменных моделей.
- `internal/usecase/trip/{create,get,finish}` выполняет сценарии через интерфейсы.
- `internal/http/trip/{create,get,finish}` содержит HTTP-обработчики.
- `internal/http/domainerror` единожды переводит ошибки в `Problem`.
- `internal/repository/trip` выполняет параметризованные запросы через squirrel и pgx.
- `internal/infra` содержит пул, контекстный менеджер транзакций и телеметрию.

У каждого действия свой пакет. Неэкспортируемые интерфейсы находятся в
`contract.go` потребителя: он определяет нужные методы, а реализация зависит
от этого контракта. Моки лежат рядом с тестами. Правила импортов проверяет depguard.
OpenAPI-код оставлен в `api/`, как в первой лабораторной и общих соглашениях курса;
это позволяет сохранить существующую команду генерации и импорты контракта.

## Тесты и качество

```bash
make generate
make lint
make test
make test-integration
```

`make test` запускает unit-тесты с `-race -count=2` и печатает покрытие.
Домен и каждый usecase покрыты более чем на 50%. Тестируются переходы статусов,
валидация, доменные ошибки, обработчики и middleware с восстановлением паники.

`make test-integration` использует `DATABASE_URL` из локального `.env`, требует
запущенные PostgreSQL и Redpanda и запускает тесты с тегом `integration`, `-race -count=2`.
Каждый тест создаёт отдельную схему, применяет существующие миграции и удаляет
схему после завершения. Рабочие таблицы сервиса не затрагиваются. Проверяются
CRUD, конфликты, конкурентный finish, rollback обеих вставок при ошибке,
вложенные транзакции, rollback при панике и таймаут ожидания соединения.
Consumer-тесты создают отдельные топики и группу, публикуют реальные сообщения
и проверяют БД, дубли и DLQ. Тестовые топики, группы и схемы удаляются.

## Телеметрия

Порядок middleware: `Recover → Tracing → Logging → Metrics → router`.
Маршрут предварительно сопоставляется через chi, поэтому имя спана и метрики
содержат шаблон `/api/v1/trips/{tripId}`, включая счётчик активных запросов.
Неизвестные маршруты получают фиксированное значение `unmatched`.

HTTP-спаны создаёт `otelhttp`. HTTP-метрики регистрируются отдельным middleware;
встроенные метрики `otelhttp` отключены, чтобы не считать запросы дважды.
DB-спаны создаёт `otelpgx` на уровне пула. Тонкая обёртка добавляет имя таблицы
и histogram `db.client.operation.duration` с обязательными атрибутами.
Автоматические prepare-спаны исключены режимом `QueryExecModeExec`, параметры
SQL в телеметрию не отправляются.

Usecase после успешного commit увеличивает бизнес-счётчик через интерфейс
и пишет бизнес-событие. JSON-логгер передаётся зависимостью, его handler добавляет
`trace_id` и `span_id` из контекста. Middleware пишет одну запись на запрос;
при панике в неё попадает стектрейс, клиент получает безопасный `500`.

Экспорт идёт асинхронно по OTLP, сэмплирование читает стандартный OTel SDK.
Недоступность коллектора не блокирует HTTP-запросы. Shutdown ждёт HTTP-запросы,
дожидается gRPC, consumer и воркеров, закрывает соединения и сбрасывает
телеметрию в общем бюджете `SHUTDOWN_TIMEOUT`.

URL интерфейсов показывает `tripgoctl connect`. В Grafana Explore выберите
Prometheus и выполните:

```promql
http_server_request_duration_seconds_count
tripgo_trips_created_total
tripgo_trips_completed_total
db_client_operation_duration_seconds_count
http_server_active_requests
```

Встроенный учебный dashboard может содержать метрики другого сервиса;
для проверки TripGo используйте Explore. Скриншоты и результаты проверки
для описания PR находятся в [docs/lab2-verification.md](docs/lab2).

## Опрос устаревших поездок

```text
PostgreSQL → сканер по тикеру → FIFO-канал → фиксированный пул воркеров → Push Service
HTTP сохранения координаты → транзакция → отмена задачи в очереди
```

Компонент находится в `internal/worker/positions`, gRPC-гейтвей — в
`internal/gateway/push`. Интерфейсы репозитория, гейтвея и тикера объявлены
на стороне потребителей. В тестах тикер управляется вручную, без `time.Sleep`.

| Переменная | Назначение | Значение в `.env.example` |
|---|---|---|
| `POSITION_CHECK_INTERVAL` | период выборки и повторного запроса координаты | `30s` |
| `POSITION_STALE_AFTER` | максимальный возраст координаты | `60s` |
| `POSITION_WORKERS` | число воркеров | `4` |
| `POSITION_QUEUE_SIZE` | вместимость канала | `100` |
| `PUSH_GRPC_ADDR` | gRPC-адрес Push Service | брать из `.env` от `tripgoctl` |
| `PUSH_REQUEST_TIMEOUT` | таймаут задачи и gRPC-вызова | `1s` |

После `tripgoctl environment start` выполните `tripgoctl connect`, `make migrate`
и `make run`. В `environment.toml` для текущей работы нужны `lab = 5` и
компоненты `postgres`, `observability`, `push`, `redpanda`. Логи заглушки:

```bash
tripgoctl environment logs push-service
```

Каждый тик выполняет один SQL-запрос без LIMIT: только активные поездки,
`COALESCE(last_position_at, started_at) < now() - POSITION_STALE_AFTER`,
сначала самые старые. Сканирование последовательное, тики не накладываются.
Частичный покрывающий индекс использует то же выражение и условие статуса.
Время последней отправки не хранится: следующий запрос возможен на следующем
тике, когда предыдущая задача уже обработана.

Постановка в канал неблокирующая. При заполнении задача получает `dropped`,
увеличивается `tripgo.stale_checks{result="dropped"}` и пишется Warn.
Поездка остаётся в PostgreSQL и снова попадёт в выборку. Число задач в памяти
ограничено ёмкостью канала и количеством воркеров; горутин на поездку нет.
Выборка всех подходящих строк остаётся упрощением этой лабораторной.

Карта ожидающих и выполняющихся задач защищена mutex. Поездка находится в ней
до завершения обработки, поэтому следующий тик не добавляет её повторно.
После успешного commit координаты usecase удаляет задачу из карты. Физически
старый элемент остаётся в канале до чтения, но воркер его пропускает. Проверяется
идентичность записи, поэтому старый элемент не может выполнить или удалить
новую задачу той же поездки. Вызов, уже выполняющийся в гейтвее, отменяется через
контекст; уже доставленный пуш отозвать невозможно.

Сохранение координаты блокирует поездку через `SELECT FOR UPDATE`, проверяет
активный статус, вставляет точку и обновляет время в одной транзакции.
`GREATEST(last_position_at, recorded_at)` вычисляется в SQL: запоздавшая точка
сохранится в маршруте, но не уменьшит `last_position_at`. Маршрут сортируется
по `recorded_at, id`, пустой маршрут возвращается как `[]`.

При остановке сначала завершаются HTTP и gRPC, затем consumer, отменяется сканер и закрывается
канал, воркеры дорабатывают очередь. Если общий `SHUTDOWN_TIMEOUT` исчерпан,
контексты исходящих запросов отменяются. После завершения воркеров закрываются
соединения Kafka и gRPC-клиента Push Service, пул БД и телеметрия.

Метрики: `tripgo.stale_checks{result}`, `tripgo.position_requests.queue.size`,
`tripgo.position_requests.workers.active`, `tripgo.position_requests{result}`,
`tripgo.position_requests.duration{result}`, `tripgo.positions.saved`.
Каждая задача начинает собственный трейс со span link на проверку сканера;
gRPC-вызов Push Service — вложенный клиентский спан `otelgrpc`.

```bash
make generate
make lint
make test
make test-integration
```

`make test` включает `-race -count=2`; пакеты воркеров и Push-гейтвея используют
`goleak.VerifyTestMain`. Интеграционные тесты проверяют выборку устаревших
поездок, порядок маршрута, монотонность времени и откат вставки при ошибке
обновления поездки. Новые миграции применяются и откатываются.

Материалы для PR: [проверки лабораторной 3](docs/lab3-verification.md).


## gRPC и события

Контракт поездок: `contracts/proto/trip/v1/trip_service.proto`, пакет
`tripgo.trip.v1`, сервис `TripService`. Доступны пять unary-методов:
`CreateTrip`, `GetTrip`, `FinishTrip`, `AddPosition`, `ListPositions`.
Время передаётся через `Timestamp`, деньги — `int64`, статус — enum с
`TRIP_STATUS_UNSPECIFIED = 0`. В protobuf JSON значения `int64` представлены строками.

Обработчики находятся в `internal/grpc/trip`, конвертация — в
`internal/grpc/convert`, общий перевод ошибок — в `internal/grpc/domainerror`.
Оба транспорта вызывают одни экземпляры usecase. Protobuf-типы остаются в
транспортном слое.

| Ошибка | gRPC | HTTP |
|---|---|---|
| валидация | `InvalidArgument` | `400` |
| поездка не найдена | `NotFound` | `404` |
| поездка завершена | `FailedPrecondition` | `409` |
| водитель занят | `AlreadyExists` | `409` |
| другая ошибка | `Internal` | `500` |

Цепочка unary-interceptor: tracing → logging → metrics → recover.
Восстановление паники возвращает безопасный `Internal`; внешний logging
получает исходную ошибку и стек. JSON-логгер добавляет `trace_id` и `span_id`
из контекста. Включены reflection и `grpc_health_v1`.

```bash
go tool grpcurl -plaintext localhost:9091 list
go tool grpcurl -plaintext -d '{}' localhost:9091 grpc.health.v1.Health/Check
go tool grpcurl -plaintext -d '{"trip_id":"UUID"}' localhost:9091 tripgo.trip.v1.TripService/GetTrip
```

Push-гейтвей использует опубликованный `contracts/proto/push/v1/push.proto`,
один `grpc.ClientConn` и таймаут каждого вызова. HTTP-реализация удалена.
Интерфейс и код `internal/worker/positions` не менялись. Код gRPC-ошибки
сохраняется в логе воркера и в `rpc.grpc.status_code`: `Unavailable = 14`,
`DeadlineExceeded = 4`, `ResourceExhausted = 8`.
Изменения usecase `create` и `finish` нужны для inbox и события завершения;
они не связаны с заменой Push-транспорта. Существующие position-usecase
и их тесты остались прежними.

### Топики и доставка

JSON-схемы и примеры: `contracts/events/README.md`.

| Топик | Сообщение | Ключ | Назначение |
|---|---|---|---|
| `trip.events.v1` | `TripCompletedEvent` | `trip_id` | событие завершения |
| `trip.commands.v1` | `CreateTripCommand` | `driver_id` | создание поездки |
| `trip.commands.v1.dlq` | исходное сообщение | исходный ключ | необработанная команда |

Producer отправляет событие после commit завершения. Заголовки:
`event_type=trip.completed`, `event_id`, `content-type=application/json`.
UUID `event_id` создаётся один раз и совпадает в заголовке и теле.

Событие сохраняется в outbox вместе с завершением поездки. Порядок отправки и
гарантии доставки описаны ниже.

```text
trip.commands.v1 → проверка JSON и ключа → TxManager
                                      ├→ reserve command_id + создание поездки → commit БД → commit offset
                                      ├→ command_id уже есть → duplicate → commit offset
                                      └→ ошибка → DLQ → commit offset
```

Inbox — таблица `processed_commands`. В одной транзакции сначала выполняется
`INSERT ... ON CONFLICT DO NOTHING`, затем создаются поездка и история статуса.
FK на поездку отложен до commit. Это позволяет зарезервировать команду до
создания поездки: конкурентный дубль дождётся первой транзакции и не превратится
в `driver_busy`. При любой ошибке откатываются и inbox, и поездка.

Группа `trip-service` использует ручной commit после обработки, без автокоммита.
Гарантия — at-least-once: падение после commit БД до commit offset приводит
к повторной доставке, которую поглощает inbox. Один `driver_id` попадает в одну
партицию, внутри неё команды обрабатываются последовательно. Разные партиции
обрабатываются независимо, число одновременных обработчиков ограничено
`CONSUMER_WORKERS`.

Любая ошибка валидации или создания поездки отправляет сообщение в DLQ без
прикладных повторов, включая временную ошибку БД. Ключ, исходные байты и
заголовки сохраняются; добавляются `dlq.reason`, `dlq.error`,
`dlq.original_topic`, `dlq.original_partition`, `dlq.original_offset`,
`dlq.occurred_at`. Успешная отправка в DLQ логируется как Error, затем
коммитится исходный offset: следующее сообщение продолжает обработку.
Если сама DLQ недоступна или commit offset не прошёл, offset не подтверждается;
чтение возвращается к неподтверждённой записи, чтобы не потерять сообщение.
Это повторная доставка на уровне брокера, а не ретрай бизнес-операции.

При остановке HTTP и gRPC перестают принимать запросы и дожидаются текущих,
consumer прекращает чтение и заканчивает текущее сообщение, сканер прекращает
постановку, воркеры дорабатывают очередь. Затем закрываются Kafka, Push gRPC,
PostgreSQL и телеметрия. У всех этапов один бюджет `SHUTDOWN_TIMEOUT`.
gRPC использует `GracefulStop`; принудительный `Stop` вызывается только при
исчерпании бюджета.

### Конфигурация лабораторной 4

| Переменная | Назначение | Значение по умолчанию в `.env.example` |
|---|---|---|
| `GRPC_ADDR` | адрес gRPC-сервера | `:9091` |
| `PUSH_GRPC_ADDR` | адрес заглушки Push | адрес из `.env` |
| `PUSH_REQUEST_TIMEOUT` | таймаут Push-вызова | `1s` |
| `BROKER_BROKERS` | Kafka-брокеры через запятую | адрес из `.env` |
| `TRIP_EVENTS_TOPIC` | топик событий | `trip.events.v1` |
| `TRIP_COMMANDS_TOPIC` | топик команд | `trip.commands.v1` |
| `TRIP_COMMANDS_DLQ_TOPIC` | топик DLQ | `trip.commands.v1.dlq` |
| `CONSUMER_GROUP` | consumer-группа | `trip-service` |
| `CONSUMER_WORKERS` | параллелизм партиций | `4` |
| `BROKER_REQUEST_TIMEOUT` | таймаут публикации, commit и запросов lag | `3s`, минимум `1s` |
| `COMMAND_PROCESSING_TIMEOUT` | бюджет обработки сообщения с commit | `10s` |

Новые OTel-метрики:

- `rpc.server.duration{rpc.method,rpc.grpc.status_code}` — секунды;
- `rpc.client.duration{rpc.method,rpc.grpc.status_code}` — секунды;
- `messaging.publish.duration{messaging.destination.name}` — секунды;
- `tripgo.events.published{result="ok|error"}`;
- `tripgo.commands.consumed{result="ok|duplicate|dlq"}`;
- `tripgo.consumer.lag` — суммарный lag группы, обновляется каждые 5 секунд.

Материалы для описания PR: [проверки лабораторной 4](docs/lab4-verification.md).


## Устойчивость

Каждая попытка Push RPC, включая повторную, расходует один токен общего для
воркеров token bucket. Под мьютексом пополняем баланс на `RPS × прошедшее время`
до `burst`, затем списываем токен. При пустом bucket сразу освобождаем воркер.
Если координаты по-прежнему устарели, сканер снова подберёт поездку.

| Настройка | Значение | Назначение |
|---|---|---|
| PUSH_REQUEST_TIMEOUT | 1s | Общий бюджет Push-задачи, включая ожидание и все попытки |
| PUSH_RETRY_MAX_ATTEMPTS | 3 | Максимум вызовов за операцию, включая первый |
| PUSH_BACKOFF_INITIAL | 100ms | Задержка перед первым повтором |
| PUSH_BACKOFF_MULTIPLIER | 2 | Множитель для последующих задержек |
| PUSH_BACKOFF_MAX | 2s | Потолок задержки |
| PUSH_BACKOFF_JITTER | 0.2 | Случайное отклонение до 20% в обе стороны с учётом потолка |
| PUSH_RATE_LIMIT_RPS | 20 | Токенов в секунду на экземпляр сервиса |
| PUSH_RATE_LIMIT_BURST | 40 | Вместимость bucket и начальный запас |
| BROKER_REQUEST_TIMEOUT | 3s | Общий бюджет одной публикации в Kafka |
| OUTBOX_POLL_INTERVAL | 1s | Период чтения outbox |
| OUTBOX_BATCH_SIZE | 100 | Максимум событий в одной пачке |

Push повторяет временные ошибки Unavailable, DeadlineExceeded, Internal и
ResourceExhausted. Для последней учитывает Retry-After (секунды или HTTP-дата
в gRPC metadata) и gRPC RetryInfo. Каждый повтор отправляет тот же request_id.
Ошибки валидации и прав доступа завершают задачу сразу. Локальное исчерпание
токенов также завершает её сразу. При отмене контекста ожидание прерывается.

Kafka writer использует тот же backoff для событий и DLQ при временных ошибках
протокола и транспорта. Метрики `tripgo.retry.attempts{operation,outcome}`
и `tripgo.ratelimit.decisions{operation,result}` показывают повторы и решения
лимитера.

## Transactional Outbox — вариант A

Выбран outbox, чтобы после успешного finish событие переживало недоступность
Kafka. Обновление поездки, история и JSON-событие записываются одним
`TxManager.Do`. Ошибка вставки события откатывает всю транзакцию.

На каждом тике publisher выбирает готовые события с `FOR UPDATE SKIP LOCKED`.
До фиксации результата отправки строки остаются заблокированы. Для каждой
поездки доступно только самое раннее неопубликованное событие, даже если его
повтор отложен или строку уже захватила другая реплика. После подтверждения
брокера publisher записывает `published_at`. При неудаче увеличивает
`attempts`, сохраняет `last_error` и рассчитывает `next_attempt_at`. Лимит
попыток относится к одному вызову writer. Сама запись остаётся в БД для новых
циклов публикации.

Гарантия доставки — at-least-once при восстановлении БД и брокера. Сбой после
подтверждения Kafka, но до commit PostgreSQL может привести к повторной
публикации. Тело, ключ и `event_id` сохраняются при повторе. Внешний
потребитель может распознать дубль по `event_id`.

`tripgo.outbox.pending` — количество ожидающих событий,
`tripgo.outbox.age` — возраст старейшего из них в секундах,
`tripgo.outbox.published{result}` — результаты отправки.
Проверки для PR — [лабораторная 5](docs/lab5-verification.md).
