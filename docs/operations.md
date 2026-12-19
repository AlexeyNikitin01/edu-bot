# Запуск и эксплуатация

[Оглавление](README.md) · [Разработка и проверки](development.md)

## Запуск из исходников

Подготовьте Go 1.27.5, доступные PostgreSQL и Redis и токен Telegram-бота. `go.mod` задаёт Go 1.27, а Taskfile и Dockerfile используют Go 1.27.5. Если установлен Go 1.21 или новее, выбор нужной версии можно поручить Go с помощью `$env:GOTOOLCHAIN = 'go1.27.5+auto'`.

1. Выполните `Copy-Item etc/config_example.yml etc/config.yml` из корня репозитория.
2. Заполните `token`, подключение к PostgreSQL и `cache.addr`. Для PostgreSQL и Redis, запущенных через `docker compose up -d db redis`, используйте `127.0.0.1:1212` и `127.0.0.1:6379` соответственно. Учётные данные указаны в [Compose](../docker-compose.yml).
3. Выполните `go run ./cmd` или `task run`. После сообщения о запуске отправьте боту `/start`. Для остановки нажмите Ctrl+C.

## Локальный MCP

1. Примените миграции проекта к PostgreSQL, которую использует бот. Укажите её DSN в `MCP_POSTGRES_DSN`.
2. Скопируйте `etc/mcp_credentials_example.yml` в локальный `etc/mcp_credentials.yml` и задайте его абсолютный путь в `MCP_CREDENTIALS_FILE`. Запишите ID действующего обучающегося и SHA-256 от строки токена. Для токена сгенерируйте 32 случайных байта и представьте их 64 строчными шестнадцатеричными символами.
3. Выполните `task build:mcp`. В настройках локального клиента выберите `stdio`, укажите абсолютный путь к бинарнику `bin/edu-mcp` или `bin/edu-mcp.exe` и передайте переменные среды дочернему процессу. Исходный токен укажите в `MCP_ACCESS_TOKEN`.

Процесс обслуживает одного обучающегося. Для второго подключения используйте отдельный процесс с его токеном. Для диагностики запуска используйте `task run:mcp`. Диагностика направляется в stderr, сообщения MCP — в stdout. [Руководство по проверке MCP](../specs/003-add-mcp-crud/quickstart.md)

Для Docker подготовьте тот же `etc/mcp_credentials.yml` и локальный файл окружения `.env.mcp` с `MCP_ACCESS_TOKEN` и `MCP_POSTGRES_DSN`. Укажите в DSN адрес PostgreSQL в сети Compose `db:5432`. После обновления бота и применения миграций соберите образ командой `docker compose --profile mcp build edu-mcp`. Команда запуска для MCP-клиента — `docker compose --ansi never --progress quiet --env-file .env.mcp run --rm --no-deps -T edu-mcp`. Запускайте её из корня проекта или передайте абсолютные пути через `--project-directory` и `--env-file`. Контейнер запускается на каждое подключение и завершается при закрытии входного потока.

Чтобы начать новый тег, вызовите `tags_create` с его именем, текстом первого вопроса и ответами. Для следующих вопросов передайте возвращённый `tag.id` в `questions_create` или `questions_put_many`. [Контракт инструментов MCP](../specs/003-add-mcp-crud/contracts/mcp-tools.md)

## Конфигурация бота

`CONFIG_PATH` задаёт путь к файлу. По умолчанию используется `./etc/config.yml` относительно рабочей директории процесса. Разделы `psql` и `cache` обязательны. Значения из таблицы, заданные в окружении, переопределяют YAML, включая пустую строку. [Загрузчик конфигурации](../internal/config/config.go)

| Поле YAML | Назначение | Переопределение |
| --- | --- | --- |
| `token` | Токен бота | — |
| `psql.host`, `psql.port` | Адрес PostgreSQL | `POSTGRES_HOST`, `POSTGRES_PORT` |
| `psql.user`, `psql.pass`, `psql.dbname`, `psql.sslmode` | Пользователь, пароль, база и режим TLS | — |
| `cache.addr`, `cache.pass` | Адрес и пароль Redis | `REDIS_ADDR`, `REDIS_PASSWORD` |
| `cache.user`, `cache.db` | Пользователь ACL и номер базы Redis | — |
| `cache.max_retries`, `cache.dial_timeout`, `cache.read_timeout`, `cache.write_timeout` | Настройки повторов и тайм-аутов клиента Redis | — |
| `cache.ttl.day` | Длительность для черновиков и резервов в формате Go, например `168h`. При отсутствующем или неположительном значении используется 7 дней. | — |
| `telemetry.metrics_addr` | Адрес HTTP-сервера метрик, например `127.0.0.1:8080`. Пустое значение отключает сервер. | `TELEMETRY_METRICS_ADDR` |
| `telemetry.traces_url` | Полный URL приёмника OTLP/HTTP, включая `/v1/traces`. Пустое значение отключает экспорт. | `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` |

Таблица перечисляет параметры, которые использует запущенный бот. В примере YAML сохранились поля прежней конфигурации PostgreSQL, а в структуре Redis есть дополнительные поля пула. Фактические настройки подключения видны в [клиенте PostgreSQL](../internal/adapters/postgres/client.go) и [клиенте Redis](../internal/adapters/redis/client.go). Рабочий `etc/config.yml` исключён из Git. [Правила исключения](../.gitignore)

## Docker Compose

Для первого запуска используйте [быстрый старт](README.md#быстрый-старт). Compose монтирует конфигурацию в `/app/etc/config.yml` только для чтения. Путь к файлу на хосте можно задать переменной `BOT_CONFIG_FILE`. Параметры `psql.user`, `psql.pass`, `psql.dbname` и `psql.sslmode` задаются в YAML. [Compose](../docker-compose.yml)

| Сервис | Адрес с хоста | Назначение |
| --- | --- | --- |
| `db` | `127.0.0.1:1212` | PostgreSQL, том `pgdata` |
| `redis` | `127.0.0.1:6379` | Redis с AOF, том `redisdata` |
| `edu-bot` | `http://127.0.0.1:28080/metrics` | Telegram long polling и метрики |
| `prometheus` | `http://127.0.0.1:9090` | Сбор метрик раз в 10 секунд |
| `grafana` | `http://127.0.0.1:3000` | Дашборд «Операции TimeClickEducationBot» |
| `jaeger` | `http://127.0.0.1:16686` | Поиск трасс сервиса `tg-bot` |

`docker compose ps` показывает состояние контейнеров. `docker compose logs -f edu-bot` открывает журнал. `docker compose down` останавливает стек с сохранением именованных томов. Опция `-v` удаляет тома PostgreSQL и Redis вместе с данными.

## Миграция PostgreSQL

При запуске бот проверяет подключение и применяет встроенные миграции Goose с сессионной блокировкой PostgreSQL. [Код запуска миграций](../migrations/postgres.go) · [SQL версии 5](../migrations/postgres/00005_schema.sql)

| Состояние базы | Что происходит |
| --- | --- |
| Пустая база | Создаются таблицы и журнал версий Goose. |
| Прежняя схема версии 5 с `dirty = false` | Goose отмечает версию 5 в `goose_db_version`, существующая схема используется дальше. |
| Прежняя схема версии 1–4 | Запуск прерывается. Перед переходом на Goose требуется обновить схему предыдущим выпуском бота до версии 5. |
| Прежняя схема с `dirty = true` | Запуск прерывается. Нужно восстановить согласованное состояние миграции прежним инструментом. |

Ручной эквивалент применения схемы — `make up` с установленным Goose и строкой подключения в `DATABASE_URL`. На новой схеме `make down` и `make reset` могут удалить таблицы вместе с данными. Для схемы, принятой от `golang-migrate`, откат версии 5 блокируется. [Makefile](../Makefile)

## Наблюдаемость

- **Prometheus.** В разделе Targets проверьте состояние цели `tg-bot`. После действия в Telegram запросите `sum by (operation, outcome) (rate(tg_bot_operations_total[5m]))`. Длительность операций записывается в гистограмму `tg_bot_operation_duration_seconds`. [Настройки сбора](../deploy/observability/prometheus.yml)
- **Grafana.** Дашборд показывает число операций в секунду, долю ошибок и p95 длительности по операциям. Источник данных и дашборд подключаются при запуске контейнера. [Дашборд](../deploy/observability/grafana/dashboards/learning.json) · [Настройки подключения](../deploy/observability/grafana/provisioning)
- **Jaeger.** Ищите сервис `tg-bot`. Сохранение черновика даёт сегменты `redis.draft.*`, переключение паузы тега — `postgres.tag.update`, автоматическая выдача — `study.dispatch` и при отправке `telegram.delivery`. Сегменты содержат исход операции, а декоратор CRUD может добавить категорию `crud.source`. [Запись метрик и трасс](../internal/adapters/telemetry/telemetry.go) · [Декоратор CRUD](../internal/adapters/telemetry/crud.go)

Для MCP задайте отдельный адрес метрик в `TELEMETRY_METRICS_ADDR`, например `127.0.0.1:28081`, и URL OTLP/HTTP в `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT`. Добавьте адрес метрик как цель сбора в Prometheus, который обслуживает действующий источник данных Grafana. Для контейнерного Prometheus укажите достижимый из контейнера адрес. В существующих панелях найдите операции с префиксом `mcp.`, включая счётчики вызовов, ошибки и длительность.

В Jaeger для сервиса `tg-bot` откройте операцию `mcp.question.get` или `mcp.task.put_many`. В успешной трассе видны вложенные сегменты проверки обучающегося `postgres.learner` и операции с карточками `postgres.question.*` с атрибутом `crud.source=mcp`. Для запроса, отклонённого схемой, сегмент MCP содержит исход `error`. [Конфигурация Prometheus](../deploy/observability/prometheus.yml) · [Дашборд Grafana](../deploy/observability/grafana/dashboards/learning.json)

## Диагностика

| Симптом | Что проверить |
| --- | --- |
| Сбой чтения конфигурации | Рабочую директорию, значение `CONFIG_PATH` и существование YAML. Для Compose проверьте путь на хосте в `BOT_CONFIG_FILE`. |
| Бот перезапускается после запуска Compose | Журнал `edu-bot`, готовность `db` и `redis`, учётные данные и режим TLS. `depends_on` задаёт порядок старта, подключения проверяет сам бот. |
| Клиент Telegram не создаётся | Токен в YAML и доступ процесса к Telegram API. |
| Обычная карточка не пришла | Срок `time_repeat`, включённое повторение, паузы, правильный ответ и состояние резерва. «🌀 Дальше» освобождает текущий резерв после успешной проверки ближайшего срока, а отправку выполняет планировщик. |
| Задача отсутствует в списке тем | Убедитесь, что формулировка начиналась с `ЗАДАЧА` при создании, а карточка и тег доступны для практики. [Правила отбора](project.md#сценарии-в-telegram) |
| После сохранения бот просит проверить каталог | Откройте каталог и проверьте результат записи перед повторным созданием. Если карточка уже есть, закройте оставшийся черновик через `/cancel`. |
| Метрика или трасса для действия отсутствует | Проверьте конфигурацию, выполните действие, дождитесь следующего сбора Prometheus или экспорта трасс и проверьте выбор сервиса в Jaeger. |

## Развёртывание из GitHub Actions

При пуше в `main` workflow `prod` выполняет тесты, собирает Linux-бинарник `edu` из `./cmd`, передаёт его на сервер по SSH и перезапускает пользовательский сервис `timeclick-education-bot.service`. Бинарник доступен в артефакте `edu-linux`, вывод тестов — в `go-test-log`. [Workflow](../.github/workflows/deploy.yml)

На сервере один раз подготовьте учётную запись для деплоя.

1. Создайте доступный для записи каталог `~/tg-bot` и разместите конфигурацию в `~/tg-bot/etc/config.yml`. В ней укажите действительные адреса PostgreSQL и Redis, доступные серверу. [Пример конфигурации](../etc/config_example.yml)
2. Включите запуск пользовательского systemd при выходе из SSH командой `sudo loginctl enable-linger USER`, где `USER` — значение `SSH_USERNAME`.
3. Если на сервере уже работает экземпляр бота с тем же токеном, остановите его перед первым запуском нового сервиса.

Задайте секреты `SSH_HOST`, `SSH_USERNAME` и `SSH_PRIVATE_KEY`. Для зашифрованного ключа задайте `SSH_KEY_PASSPHRASE`. По умолчанию используется порт 22 и архитектура Linux AMD64. Для другого порта задайте `SSH_PORT`, для Linux ARM64 — переменную репозитория `BOT_GOARCH=arm64`. Для проверки ключа сервера можно задать `SSH_HOST_FINGERPRINT`.

Actions показывает этап и код ошибки деплоя. Журнал процесса доступен на сервере под пользователем деплоя.

```bash
journalctl --user -u timeclick-education-bot.service -n 50
```
