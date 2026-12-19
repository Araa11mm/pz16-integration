# ПЗ16: интеграционное тестирование Notes API с PostgreSQL в Docker

Выбран вариант A задания: тестовая PostgreSQL 16 запускается через Docker Compose.
Go 1.27.2, chi/v5 v5.5.0, pgx/v5 v5.13.0 (database/sql), testify v1.12.1.
Проверяется полный путь HTTP → chi → handler → service → SQL repository → PostgreSQL.
API и тесты используют одну функцию сборки `internal/app.NewRouter`.

## Структура

```text
cmd/api/                    запуск API (не обязателен для тестов)
internal/app/               сборка реальных слоёв приложения
internal/core/              модель заметки, сервис, ошибки
internal/db/                подключение, миграция и триггер
internal/http/              chi и HTTP-обработчики
internal/repo/              SQL-репозиторий; memory-репозиторий для прежних unit-тестов
integration/                интеграционные тесты, build tag integration
integration/testdata/       SQL-фикстуры
docker-compose.yml          отдельная тестовая PostgreSQL
```

## Подготовка Docker

Открыть Docker Desktop, дождаться Engine running. В PowerShell проекта:

```powershell
docker version
docker compose version
docker compose up -d --wait
docker compose ps
```

Первый запуск скачивает образ `postgres:16`. Сервис `pg` публикует только
`127.0.0.1:54321`, база `notes_test`, учебные пользователь/пароль `test`/`test`.
Healthcheck проверяет готовность PostgreSQL. Установленная отдельно PostgreSQL
на порту 5432 в этом проекте не используется. Данные контейнера находятся
в собственном томе Compose-проекта `pz16-integration`.

## Проверки и запуск интеграционных тестов

```powershell
go mod tidy
go fmt ./...
go vet ./...
go test -count=1 ./...
$env:TEST_DB_DSN = "postgres://test:test@127.0.0.1:54321/notes_test?sslmode=disable"
go test -tags integration -v -count=1 -parallel 4 ./integration/...
```

Обычный `go test ./...` проверяет unit-тесты и не запускает Docker-зависимые
тесты. Для интеграционного прогона нужен тег `integration`. Если TEST_DB_DSN
не задан, выбранный интеграционный тест завершится ошибкой, а не будет молча
пропущен. При несовпадении имени базы с `notes_test` подключение отклоняется.
`.env.example` — шаблон; автоматической загрузки `.env` нет.

Проверка независимости в другом порядке (включает повторное выполнение):

```powershell
go test -tags integration -v -count=2 -shuffle on -parallel 4 ./integration/...
```

Для сохранения реальных логов:

```powershell
New-Item -ItemType Directory -Path .\results -Force | Out-Null
docker compose ps | Tee-Object -FilePath .\results\compose-ps.txt
go test -tags integration -v -count=1 -parallel 4 ./integration/... | Tee-Object -FilePath .\results\integration.txt
```

## Изоляция, схема, фикстуры и очистка

Каждый верхнеуровневый тест создаёт новую схему `pz16_it_<24 hex>` и
собственный sql.DB с `search_path`, заданным через конфигурацию pgx для
каждого подключения. Случайное имя предотвращает пересечения имён, а не
заменяет проверку изоляции. Имя проверяется регулярным выражением и цитируется
через `pgx.Identifier.Sanitize`. Все семь тестов допускают t.Parallel().

Миграция в транзакции создаёт таблицу notes, CHECK для непустого заголовка
длиной до 200 символов, индекс и триггер updated_at. Временные поля TIMESTAMPTZ,
NOT NULL, по умолчанию now(). Триггер обновления использует clock_timestamp().
Миграция применяется дважды, что дополнительно проверяет её повторное применение.
Для нового производственного проекта потребуются версионированные миграции.

SQL-фикстура встроена в тест через go:embed и создаёт три заметки с известными
значениями. Для проверки триггера задана старая updated_at; Sleep не нужен.
В t.Cleanup сначала останавливается httptest.Server, затем закрывается пул,
удаляется только собственная созданная схема и проверяется её отсутствие.
Административное подключение закрывается последним. Таблицы public не очищаются.

## Что проверяется

| Тест | Проверки |
|---|---|
| TestCreateAndGetNote | POST 201, ID, Location, JSON, заголовки, GET 200; независимый SELECT полей из БД |
| TestUpdateNoteAndDatabaseTrigger | PATCH 200, сохранение title/createdAt, новая updatedAt; прямой SQL доказывает работу триггера |
| TestDeleteNote | DELETE 204 без тела, отсутствие строки в БД, GET 404 и повторное DELETE 404 |
| TestListPaginationAndFilter | стабильный порядок ID, limit/offset, поиск подстроки без учёта регистра, пустой массив |
| TestMissingNote | GET/PATCH/DELETE 404 для отсутствующего ID |
| TestInvalidRequestsLeaveDatabaseUnchanged | неверные ID, JSON, поля, заголовки, пустой PATCH и пагинация; БД остаётся прежней; CHECK действует напрямую |
| TestDatabaseTransactionRollback | запись внутри SQL-транзакции исчезает после Rollback; HTTP возвращает 404 |

Ответы разбираются в типизированные структуры с проверкой JSON-ошибок.
JSON содержит createdAt и updatedAt в формате RFC3339; SQL значения сравниваются
с полями HTTP-ответов. Проверяются Content-Type, Cache-Control и Location.
Ошибки 400/404/415 имеют JSON error. Ошибки БД журналируются сервером, клиент
получает internal_error. В настройках подключения DSN и пароль не выводятся.

Rollback-тест является отдельной проверкой реальной БД: HTTP-операции не
оборачиваются фиктивной общей транзакцией, поскольку используют другие подключения.
HTTP-сервер для каждого теста создаётся httptest.NewServer на свободном порту
и закрывается автоматически. Отдельно запускать cmd/api для тестов не надо.

## Ручной запуск API (дополнительно)

```powershell
$env:TEST_DB_DSN = "postgres://test:test@127.0.0.1:54321/notes_test?sslmode=disable"
$env:APP_ADDR = "127.0.0.1:8086"
go run ./cmd/api
```

Маршруты: GET /health; POST/GET /api/v1/notes;
GET/PATCH/DELETE /api/v1/notes/{id}. Список: limit=1..200 (по умолчанию 50),
offset=0..1000000, q — подстрока заголовка без учёта регистра. Порядок по ID.
Ручной API использует схему public в отдельной notes_test; тесты — собственные схемы.
Ctrl+C корректно останавливает API и закрывает пул.

## Завершение работы

После окончания тестов и остановки ручного API:

```powershell
docker compose down -v
```

Команда удаляет контейнер и собственный том этого Compose-проекта.
Для следующих тестов снова выполните `docker compose up -d --wait`.
Исходники, логи результатов и README сохраняются в Git, EXE и .env исключены.

## Выводы

Интеграционные тесты проверяют реальные HTTP-маршруты вместе с PostgreSQL.
Миграция создаёт таблицу, ограничения, индекс и триггер обновления времени.
Фикстуры задают известные данные для обновления, удаления, фильтрации и пагинации.
Раздельные схемы и cleanup обеспечивают независимость тестов и параллельный запуск.
Проверки сравнивают статусы, заголовки, JSON и SQL-эффекты, включая откат транзакции.
В отличие от unit-тестов, запуск требует готового Docker Engine и загрузки образа.
Для развития проекта стоит добавить версионированные миграции, более крупные наборы данных и CI.

## Подтверждённые результаты (19.12.2026)

Сборка API, `go vet` и обычные тесты завершились успешно.
Docker Desktop 4.103.0, Engine 29.10.2, Compose 5.8.1, WSL 3.0.5.0;
контейнер postgres:16 имел статус healthy и порт 127.0.0.1:54321.

| Прогон | Успешные тесты верхнего уровня | Успешные именованные подтесты | Время пакета |
|---|---:|---:|---:|
| Один запуск, parallel 4 | 7 | 13 | 0.229s |
| Два запуска с shuffle, parallel 4 | 14 (7×2) | 26 (13×2) | 0.355s |

Оба прогона завершились PASS. Число оставшихся схем pz16_it_ после тестов — 0.
Время пакета включает запуск и завершение тестов; при параллельной работе
оно не равно сумме длительностей отдельных кейсов и не является нагрузочным бенчмарком.

| Тест | Статус | Время в первом прогоне, с |
|---|---|---:|
| TestMissingNote | PASS | 0.07 |
| TestCreateAndGetNote | PASS | 0.07 |
| TestDeleteNote | PASS | 0.08 |
| TestUpdateNoteAndDatabaseTrigger | PASS | 0.08 |
| TestDatabaseTransactionRollback | PASS | 0.06 |
| TestListPaginationAndFilter | PASS | 0.05 |
| TestInvalidRequestsLeaveDatabaseUnchanged | PASS | 0.06 |

Логи содержат реальные HTTP-проверки POST 201, GET 200/404/400,
PATCH 200/404/400 и DELETE 204/404, а также POST 415 при неверном Content-Type.
Кроме HTTP проверены данные SQL, триггер updated_at, CHECK и Rollback.
Параллельные повторные запуски с собственными схемами прошли в перемешанном порядке.
Это проверяет независимость данного набора, но не исключает все возможные дефекты API.

Сохранены `results/compose-ps.txt`, `integration.txt`, `integration-repeat.txt`,
`cleanup.txt` и машинная сводка `summary.json`. Очистка после каждого теста
подтверждена дополнительным SQL-запросом к pg_namespace.
