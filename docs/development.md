# Разработка и проверки

[Оглавление](README.md) · [Архитектура](architecture.md)

## Команды

Выполняйте команды из корня репозитория. Taskfile выбирает Go 1.27.5 через `GOTOOLCHAIN`. [Taskfile](../Taskfile.yaml)

| Команда | Что делает |
| --- | --- |
| `task run` | Запускает бота с рабочей конфигурацией. |
| `task build` | Собирает `bin/edu`, на Windows — `bin/edu.exe`. |
| `task build:mcp` | Собирает `bin/edu-mcp`, на Windows — `bin/edu-mcp.exe`. |
| `task run:mcp` | Запускает локальный MCP через `stdio`. |
| `task test` | Запускает `go test ./...` с отключёнными интеграциями PostgreSQL, Redis и Jaeger. |
| `task test:integration` | Запускает проверки PostgreSQL, Redis и миграций с тестовыми подключениями. |
| `task test:mcp:integration` | Проверяет MCP через SDK и настоящий бинарник с отдельной тестовой PostgreSQL. |
| `task lint` | Проверяет зависимости слоёв, Go-код, форматирование, пустые строки, YAML конфигурации линтера, Taskfile и workflow, а также пробелы в Git diff. |
| `task check` | Выполняет `task test` и `task lint`. |

Без Task базовые проверки доступны через `go test ./...`, `go build ./...` и `git diff --check`. Для проверки одной области передайте путь пакета, например `go test ./internal/domain/progress`. При использовании прямого вызова `go test` интеграционные тесты включаются, если заданы их переменные окружения.

## Интеграционные тесты

Для MCP укажите отдельную базу в `TG_BOT_TEST_POSTGRES_DSN` и выполните `task test:mcp:integration`. Тесты применяют миграции в изолированных схемах. Клиент SDK запускает бинарник, проверяет две редакции протокола и закрывает входной поток для проверки завершения процесса. [Руководство по приёмке MCP](../specs/003-add-mcp-crud/quickstart.md)

Используйте отдельные тестовые экземпляры. PostgreSQL-тесты применяют миграции во временных схемах. Клиент Redis в тестах принимает адрес `host:port`, поэтому в примере используется тестовый Redis без пароля с портом на loopback. [Подготовка интеграции CRUD](../specs/002-generic-crud-ports/quickstart.md#интеграция-и-блокировки)

```powershell
docker run --rm -d --name tg-bot-test-pg -p 127.0.0.1:15432:5432 -e POSTGRES_DB=tg_bot_test -e POSTGRES_PASSWORD=test postgres:15
docker run --rm -d --name tg-bot-test-redis -p 127.0.0.1:16379:6379 redis:7-alpine
docker exec tg-bot-test-pg pg_isready -h 127.0.0.1 -U postgres -d tg_bot_test
docker exec tg-bot-test-redis redis-cli ping
```

После `accepting connections` и `PONG` выполните проверки.

```powershell
$env:TG_BOT_TEST_POSTGRES_DSN = 'postgres://postgres:test@127.0.0.1:15432/tg_bot_test?sslmode=disable'
$env:TG_BOT_TEST_REDIS_ADDR = '127.0.0.1:16379'
task test:integration
```

Без Task используйте `go test -count=1 -v ./internal/adapters/postgres ./internal/adapters/redis ./migrations`. Для проверки полного сценария на этих хранилищах выполните `go test -count=1 -v ./internal/adapters/postgres -run '^TestLearningWorkflow$'`. Он проходит через регистрацию, создание карточки, выдачу, оценку и каталог без реального Telegram. После проверок остановите временные контейнеры командой `docker stop tg-bot-test-pg tg-bot-test-redis` и очистите переменные через `Remove-Item Env:TG_BOT_TEST_POSTGRES_DSN,Env:TG_BOT_TEST_REDIS_ADDR`. [Тест сценария](../internal/adapters/postgres/workflow_integration_test.go)

Экспорт в работающий Jaeger проверяется отдельно. Укажите полный адрес приёмника в `TG_BOT_TEST_JAEGER_OTLP` и базовый URL API Jaeger в `TG_BOT_TEST_JAEGER_QUERY`. Затем выполните `go test -count=1 -v ./internal/adapters/telemetry -run '^TestJaegerDelivery$'`. В основном Compose интерфейс Jaeger доступен с хоста, а OTLP-приёмник используется внутри сети Compose. Для этого теста с хоста нужен экземпляр Jaeger с доступным OTLP-портом. [Проверка Jaeger](../internal/adapters/telemetry/telemetry_test.go)

## Где менять поведение

| Изменение | С чего начать | Чем проверить |
| --- | --- | --- |
| Интервалы и счётчики | [Домен прогресса](../internal/domain/progress) | `go test ./internal/domain/progress ./internal/application/study` |
| Кнопка, сообщение, маршрут Telegram | [Маршруты](../internal/adapters/telegram/router.go) и соответствующий обработчик | `go test ./internal/adapters/telegram` |
| Создание, поиск и редактирование | [Прикладной каталог](../internal/application/catalog) и [поиск в Telegram](../internal/adapters/telegram/browse.go) | `go test ./internal/application/catalog ./internal/adapters/telegram` |
| Подбор и оценка карточек | [Прикладное обучение](../internal/application/study), [выдача](../internal/adapters/postgres/review.go) и [практика](../internal/adapters/postgres/practice.go) | `go test ./internal/application/study` и `task test:integration` при изменении запросов |
| Хранение и миграции | [Порты](../internal/ports), [адаптеры](../internal/adapters) и [миграции](../migrations) | `task test:integration` |

Правила разработки закреплены в конституции проекта. При изменении бизнес-поведения зафиксируйте сценарий и критерии приёмки, проверьте доменные инварианты именованными табличными тестами и соблюдайте направление импортов. Изменения контракта адаптера сопровождаются интеграционной проверкой. [Конституция](../.specify/memory/constitution.md) · [Настройки линтера](../.golangci.yaml)

## Спецификации

- [Сценарии обучения и переход на гексагональную архитектуру](../specs/001-document-learning-flows/spec.md) описывают критерии приёмки, пользовательские потоки и совместимость.
- [Обобщённые CRUD-порты](../specs/002-generic-crud-ports/spec.md) описывают типизированные операции, атомарность, блокировки и декораторы.
- [Дорожная карта](../ROADMAP.md) связывает изменения с результатами.
