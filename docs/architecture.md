# Архитектура TimeClickEducationBot

[Оглавление](README.md) · [Сценарии в Telegram](project.md) · [Данные и контракты](data.md)

Приложение использует гексагональную архитектуру. Домен определяет правила работы с вопросами и прогрессом, прикладные сервисы координируют сценарии, а адаптеры связывают их с Telegram, PostgreSQL и Redis. Точка сборки находится в [cmd/main.go](../cmd/main.go).

## Направление зависимостей

Стрелки показывают зависимости пакетов Go. Вызов исходящего порта во время выполнения попадает в адаптер, переданный сервису при запуске.

```mermaid
flowchart TD
    Main["cmd/main.go"] --> Adapters["internal/adapters"]
    Main --> Application["internal/application"]
    Adapters --> Application
    Adapters --> Ports["internal/ports"]
    Adapters --> Domain["internal/domain"]
    Application --> Ports
    Application --> Domain
    Ports --> Domain
```

| Пакет | Ответственность |
| --- | --- |
| [internal/domain](../internal/domain) | Агрегат вопроса и ответы, тег и его пауза, идентификатор учащегося, расчёт интервалов и состояние прогресса. |
| [internal/application](../internal/application) | `enrollment` идентифицирует и регистрирует учащихся. `catalog` управляет черновиками, импортом, карточками и тегами. `study` координирует выдачу, оценку и практику. |
| [internal/ports](../internal/ports) | Единый пакет интерфейсов, типов данных и ошибок, которыми обмениваются прикладные сервисы и адаптеры. |
| [internal/adapters/telegram](../internal/adapters/telegram) | Запуск Telegram-бота, middleware контекста и идентификации, маршруты, кнопки, тексты, разбор CSV и доставка очередной карточки. |
| [internal/adapters/postgres](../internal/adapters/postgres) | Чтение и запись долгоживущих данных, транзакции и преобразование строк SQL в типы домена и портов. |
| [internal/adapters/redis](../internal/adapters/redis) | JSON-черновики с TTL и атомарные операции над резервами выдачи. |
| [internal/adapters/scheduler](../internal/adapters/scheduler) и [internal/adapters/telemetry](../internal/adapters/telemetry) | Периодический вызов диспетчера и наблюдаемость операций. |

## Порты и подключение адаптеров

Конструкторы прикладных сервисов принимают интерфейсы из `internal/ports`. `cmd/main.go` создаёт конкретные реализации и передаёт их сервисам. На входе Telegram использует `Identifier` для идентификации учащегося, а обработчики каталога и обучения вызывают прикладные сервисы напрямую.

| Контракт | Реализация |
| --- | --- |
| `Identifier` | `enrollment.Service` |
| `Learners`, `QuestionWriter` | `postgres.Learners`, `postgres.QuestionWriter` |
| `CatalogRead`, `CatalogWrite` | `postgres.CatalogStore` |
| `Reviews`, `DueCards` | `postgres.ReviewStore` |
| `PracticeCards` | `postgres.PracticeStore` |
| `Drafts`, `Reservations` | `redis.Drafts`, `redis.Reservations` |
| `Delivery` | `telegram.Delivery` |

## Карта кода по сценариям

| Событие | Вход | Прикладной сценарий | Хранилище или внешний вызов |
| --- | --- | --- | --- |
| Сообщение, кнопка или ответ на опрос | [Контекст](../internal/adapters/telegram/middleware.go), [идентификация](../internal/adapters/telegram/identity.go), [маршруты](../internal/adapters/telegram/router.go) | [enrollment.Service](../internal/application/enrollment/service.go) перед обработчиком события | [Поиск и регистрация учащегося](../internal/adapters/postgres/learner.go) |
| Создание вопроса или CSV | [Диалог](../internal/adapters/telegram/creation.go), [импорт](../internal/adapters/telegram/import_csv.go) | [catalog.Creation](../internal/application/catalog/creation.go) | [Черновик Redis](../internal/adapters/redis/draft.go), [транзакция записи](../internal/adapters/postgres/create_question.go) |
| Действие в каталоге | [Telegram-каталог](../internal/adapters/telegram/catalog.go) | [catalog.Management](../internal/application/catalog/manage.go) | [CatalogStore](../internal/adapters/postgres/catalog.go), [CRUD тега](../internal/adapters/postgres/tag_crud.go) |
| Время отправки карточки | [Планировщик](../internal/adapters/scheduler/worker.go) | [study.Dispatch](../internal/application/study/dispatch.go) | [Подбор в PostgreSQL](../internal/adapters/postgres/review.go), [резерв Redis](../internal/adapters/redis/reservation.go), [отправка в Telegram](../internal/adapters/telegram/review.go) |
| Оценка, «Дальше» или старый опрос | [Telegram-повторение](../internal/adapters/telegram/review.go) | [study.Review](../internal/application/study/review.go) | [Прогресс](../internal/adapters/postgres/review.go), [резерв Redis](../internal/adapters/redis/reservation.go) |
| Выбор или оценка задачи | [Telegram-практика](../internal/adapters/telegram/tasks.go) | [study.Practice](../internal/application/study/practice.go) | [Подбор по тегу](../internal/adapters/postgres/practice.go), [запись оценки](../internal/adapters/postgres/review.go) |

## Как выполняются сценарии

### Создание карточки

Telegram передаёт введённые значения в `catalog.Creation`. Шаг, тег, вопрос и ответы хранятся в черновике Redis. При сохранении `QuestionWriter` находит или создаёт тег и в одной транзакции записывает вопрос, ответы и начальный прогресс учащегося. После подтверждённого сохранения сервис удаляет черновик. При неопределённом результате фиксации транзакции черновик остаётся на шаге сохранения, а бот просит проверить каталог перед повтором. Импорт применяет ту же операцию записи к каждой корректной записи CSV.

### Автоматическая выдача и оценка

1. Планировщик вызывает `study.Dispatch.Run` по таймеру с интервалом 2 секунды. PostgreSQL возвращает учащихся с доступными карточками, затем диспетчер обрабатывает их с параллелизмом до восьми. Для учащегося без резерва он случайно выбирает одну подходящую карточку с наступившим сроком.
2. Перед отправкой диспетчер атомарно создаёт в Redis резерв с идентификатором вопроса и токеном владельца. Уже существующий резерв блокирует новую автоматическую выдачу этому учащемуся.
3. `telegram.Delivery` отправляет карточку со скрытым ответом. При подтверждённом отказе резерв снимается, при неопределённом результате сохраняется до освобождения или истечения TTL.
4. При оценке карточки с токеном `study.Review` сверяет его и идентификатор вопроса с текущим резервом. PostgreSQL блокирует строку прогресса в транзакции, а домен рассчитывает новое состояние. После успешной записи сервис сохраняет результат для повторной обработки события в памяти процесса, в пределах последних 4096 событий с идентификатором, и пытается снять соответствующий резерв.

### Ручная практика

`study.Practice` получает список тем и задачи через `PracticeCards`. PostgreSQL выбирает активную задачу по тегу, отдавая приоритет меньшей серии правильных ответов. При пропуске текущая задача исключается из подбора. Оценка использует тот же расчёт прогресса, что и обычное повторение, без обращения к резерву автоматической выдачи.

## Хранение данных

| Хранилище | Данные |
| --- | --- |
| PostgreSQL | `users` — учащиеся и блокировки. `questions`, `answers`, `tags` — материал, правильные ответы и темы. `users_questions` — прогресс учащегося по вопросу, серия, счётчики, срок и признаки активности. |
| Redis | `user:<id>:draft` — JSON-черновик создания или редактирования. `user:<id>:waiting` и `user:<id>:waiting:owner` — флаг ожидания и данные резерва. Изменения резерва выполняются Lua-скриптами с проверкой владельца при освобождении. |

Схема PostgreSQL хранится в [migrations/postgres](../migrations/postgres). Рабочие адаптеры используют `database/sql`, а сгенерированные модели SQLBoiler в [postgres/edu](../internal/adapters/postgres/edu) используются в проверках совместимости.

## Запуск, остановка и наблюдаемость

При запуске `cmd/main.go` загружает конфигурацию, подключается к PostgreSQL, применяет миграции, подключает Redis и инициализирует Telegram-клиент и наблюдаемость. Затем запускаются Telegram long polling и планировщик. При сигнале остановки процесс отменяет контекст планировщика, останавливает получение обновлений, дожидается планировщика и закрывает наблюдаемость и подключения.

Адаптер наблюдаемости передаёт контекст трассировки во вложенные операции и регистрирует результат с метками `operation` и `outcome`. При включённом HTTP-сервере Prometheus читает счётчик `tg_bot_operations_total` и гистограмму `tg_bot_operation_duration_seconds` с `GET /metrics`. Трассы отправляются по OTLP/HTTP, а конфигурация Compose направляет их в Jaeger. Дашборд Grafana хранится в [deploy/observability/grafana](../deploy/observability/grafana).
