# SkillSwap

Командный учебный проект по разработке сервиса на Go для обмена навыками между пользователями.

**Командные договорённости ЛР1:** [документ команды](TODO_LINK). Ссылка подлежит заполнению: отдельный документ в предоставленных ветках отсутствует.

[API-контракт ЛР3–ЛР4](api-contract.md) (доступен в ветках с HTTP runtime).

## Состояние проекта

ЛР1–ЛР2 и обработчик поиска ЛР3 находятся в `main` (`9d5d8a6`). HTTP runtime и операции PostgreSQL разработаны в feature-ветках. Для запуска ЛР4 используется снимок `feature/lr4-transfer`, содержащий перенос, отмену и завершение. Интеграция всех компонентов в main ещё не подтверждена. База ЛР3 для ЛР4, указанная в документации ветки: `4ab537d`; исходная реализация переноса: `8a21fc5`. Итоговый сдаваемый commit/tag: TODO после интеграции.

## Технологии

Go 1.27.1, PostgreSQL 17 (postgres:17-alpine), pgx v5.13.0, net/http, JSON, Docker Compose, GitHub Actions.

## ЛР1. Доменные контракты

| Участник | Ответственность | Реализация | PR |
| --- | --- | --- | --- |
| ФИО | Matching, доменная модель | Типы и ошибки, сопоставление предложений, тесты | [#1](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/1), [#5](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/5) |
| ФИО | Discovery | Поиск предложений | [#8](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/8) |
| ФИО | Response | Отклики и проверки | [#7](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/7) |
| ФИО | Agreement, CI | Контракт договорённостей и автоматические проверки | [#4](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/4), [#6](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/6) |

## ЛР2. Композиция и состояние

| Участник | Ответственность | Реализация | PR |
| --- | --- | --- | --- |
| ФИО | Confirm Service | Повторное принятие без повторной записи | [#9](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/9) |
| ФИО | Agreement Decide | Управление переходами договорённостей | [#14](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/14) |
| ФИО | Response storage | Хранение откликов и сценарий принятия | [#13](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/13) |
| ФИО | Read Compatibility | Учёт подтверждённых договорённостей в Matching и Discovery | [#12](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/12) |

## Изменение контракта ЛР1

`InMemoryOfferStore.GetResponsesByUser` возвращает непустой по nil пустой slice, если откликов нет; вызывающая сторона может безопасно добавлять элементы в результат. Добавлены `SaveResponse` и `GetResponse` (плюс совместимые с `response.Repo` методы `Save`/`Load`); сохранение заменяет отклик с тем же ID, а чтение отсутствующего ID возвращает `ErrNotFound`. Данные выдаются как значения, а объекты хранилищ независимы. В `agreement.Service` повторное подтверждение уже принятого отклика теперь возвращает сохранённый статус без повторной записи.

## Сценарий demo

Сначала отклик pending у обеих сторон. Подтверждение переводит его в accepted и оставляет одну запись. Повторное подтверждение — no-op с одной записью. Чтение возвращает accepted.

## ЛР3. HTTP API

| Участник | Роль | Реализация | PR / commit |
| --- | --- | --- | --- |
| ФИО | A | Команда принятия и чтение состояния, проверка прав | `4ab537d` (уточнить авторство) |
| ФИО | B | Поиск предложений, DTO, фильтрация, пагинация и тесты | [#17](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/17) |
| ФИО | C | Внешний справочник: предусмотрен интерфейс и конфигурация клиента; отдельная реализация не найдена | TODO |
| ФИО | D | HTTP runtime, middleware, shutdown, атомарное подтверждение | [#20](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/20) |

## ЛР4. PostgreSQL и транзакции

| Участник | Роль | Реализация | PR / commit |
| --- | --- | --- | --- |
| ФИО | A | Перенос резервов, проверка ревизии, command_id, PostgreSQL и HTTP API | `8a21fc5` |
| ФИО | B | Отмена, освобождение резервов, rollback и конкурентные проверки | `7b9db3d` (сверить PR) |
| ФИО | C | Самостоятельная реализация роли C не обнаружена в предоставленных архивах | TODO |
| ФИО | D | Завершение, результат обмена, освобождение резервов, интеграционные проверки | [#19](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/19) |

### Бизнес-правила и переходы

| Команда | Actor | Исходное состояние | Результат / отказ |
| --- | --- | --- | --- |
| Перенос | Любой участник; оба согласовали предложение | active, актуальная ревизия | active, новые резервы, revision + 1; иначе конфликт |
| Отмена | Любой участник | active | canceled, резервов нет, revision + 1 |
| Завершение | Любой участник | active | completed, результат и рейтинг, резервов нет, revision + 1 |
| Повтор отмены / завершения | Участник | Соответствующее терминальное состояние | Сохранённый результат, changed=false |
| Чтение | Участник | Любое | Текущее состояние; чужой объект запрещён |

Активная договорённость имеет два резерва, терминальная — ни одного. Слот не может быть занят дважды. Перенос требует двух согласий, соответствия владельцев слотов и актуальной ревизии. Повтор идентичного command_id возвращает исторический результат без записи; изменение параметров под тем же ID запрещено. Терминальный переход не обращается новым переносом.

### Транзакции и конкуренция

Все три команды используют READ COMMITTED и один SQL tx. Порядок: строка agreements (FOR UPDATE), для переноса — transfer_proposals, затем старые и новые slots по возрастанию ID. Права и состояние проверяются под блокировкой. Перенос удаляет старые резервы, создаёт новые, увеличивает ревизию, сохраняет результат команды; отмена и завершение удаляют текущие резервы и обновляют статус. Ошибка до commit откатывает изменения. Успех возвращается после подтверждённого commit. PK/FK/UNIQUE/CHECK защищают связи, уникальность и допустимые значения. Все пути записи резервов должны соблюдать общий протокол.

Если перенос первый, отмена/завершение освобождает новые резервы. Если терминальная команда первая, новый перенос отклоняется. При конкуренции отмены и завершения успешен только первый терминальный переход. При потере ответа следует прочитать состояние; для переноса доступно чтение результата command_id. Повтор выполняется с тем же идентификатором и параметрами.

### Карта проверок

| Операция | Инвариант | Проверка | Роль |
| --- | --- | --- | --- |
| Перенос | Два новых резерва, актуальная ревизия, идемпотентность | TestTransferValidation, TestTransferCallsRepository, HTTP-тесты; конкуренция с завершением/отменой | A |
| Отмена | Нет резервов, один терминальный переход | TestCancelAgreement, TestCancellationRollback, TestCancellationLockTimeout | B |
| Завершение | Результат и освобождение резервов атомарны | TestCompleteAgreement, TestCompletionRollback, TestCompletionSchema | D |
| Конкуренция | Нет двойного терминального перехода | TestCompletionCompetition, отдельные соединения, pg_blocking_pids | A/B/D |
| Таймаут | Нет частичной записи при ожидании | TestCompletionLockTimeout, TestCancellationLockTimeout | B/D |

## Запуск

Команды рассчитаны на Bash/WSL. Требуются Git, Go, Docker Compose, psql и curl.

```bash
git clone https://github.com/juliatsyganok/skillswap_lab_sem3.git
cd skillswap_lab_sem3
git switch feature/lr4-transfer
go mod download
go build ./...
```

Демонстрация ЛР2: `go run ./cmd/demo`. Для HTTP-сценария ЛР3 без БД: `go run ./cmd/api`. Перезапуск сбрасывает in-memory фикстуры. Проверка: `curl -i http://127.0.0.1:8080/healthz`.

### PostgreSQL, миграции и фикстуры

```bash
docker compose up -d --wait postgres
export SKILLSWAP_DATABASE_URL='postgres://skillswap:skillswap@127.0.0.1:5432/skillswap?sslmode=disable'
psql "$SKILLSWAP_DATABASE_URL" -v ON_ERROR_STOP=1 -f migrations/001_agreements.sql
psql "$SKILLSWAP_DATABASE_URL" -v ON_ERROR_STOP=1 -f migrations/002_completion.sql
psql "$SKILLSWAP_DATABASE_URL" -v ON_ERROR_STOP=1 -f migrations/fixtures/demo.sql
go run ./cmd/api
```

Миграции применяются один раз к пустой БД. Для сброса создайте новую пустую демо-БД и повторите команды с новым URL. Демо-учётные данные предназначены только для локального запуска. Без URL маршруты ЛР4 не регистрируются.

### Локальная конфигурация

| Переменная | По умолчанию | Назначение |
| --- | --- | --- |
| `SKILLSWAP_ADDR` | `127.0.0.1:8080` | Адрес приложения |
| `SKILLSWAP_UPSTREAM_URL` | `http://127.0.0.1:8081` | Базовый URL зависимости C |
| `SKILLSWAP_COMMAND_TIMEOUT` | `2s` | Общий бюджет обработки запроса, передаётся через context |
| `SKILLSWAP_UPSTREAM_TIMEOUT` | `3s` | Предел одного запроса клиента зависимости, включая чтение тела |
| `SKILLSWAP_UPSTREAM_DIAL_TIMEOUT` | `500ms` | Предел соединения и TLS handshake |
| `SKILLSWAP_UPSTREAM_RESPONSE_HEADER_TIMEOUT` | `3s` | Ожидание заголовков ответа зависимости |
| `SKILLSWAP_UPSTREAM_MAX_BODY` | `65536` | Лимит байт ответа, передаётся адаптеру C |
| `SKILLSWAP_READ_HEADER_TIMEOUT` | `2s` | Предел чтения заголовков входящего запроса |
| `SKILLSWAP_MAX_HEADER_BYTES` | `16384` | Лимит входящих заголовков в байтах |
| `SKILLSWAP_IDLE_TIMEOUT` | `30s` | Предел простоя keep-alive соединения |
| `SKILLSWAP_SHUTDOWN_TIMEOUT` | `5s` | Время ожидания активных запросов при остановке |

`SIGINT` или `SIGTERM` закрывает listener и запускает ожидание активных
запросов. По истечении срока процесс закрывает оставшиеся соединения,
пишет ошибку в журнал и выходит с кодом 1. Журнал JSON содержит ID, метод,
шаблон маршрута, статус и длительность. Для запроса без совпадения
пишется `unmatched`.

| `SKILLSWAP_DATABASE_URL` | не задана | PostgreSQL для приложения |
| `SKILLSWAP_TEST_DATABASE_URL` | не задана | Отдельная БД для интеграционных тестов |

Внешняя зависимость C: конфигурация клиента предусмотрена, но в изученном runtime используется LocalOfferDirectory. Отдельная команда запуска внешнего сервиса не подтверждена.

## HTTP API

Бизнес-маршруты используют X-Demo-User; это учебная идентификация, не аутентификация.

| Метод и путь | Вход | Результат |
| --- | --- | --- |
| GET /healthz | — | 200, X-Request-ID |
| PUT /v1/engagements/{id}/acceptance | без тела и query | Состояние отклика, changed |
| GET /v1/engagements/{id} | без тела и query | Состояние отклика |
| GET /v1/offers | skill, limit (1–50, default 20), offset (>=0, default 0) | items, limit, offset; обработчик не подключён к изученному runtime |
| POST /v1/agreements/{id}/transfers | command_id, proposal_id, expected_revision | agreement_id, status, revision, initiator_slot_id, partner_slot_id, command_id |
| GET /v1/agreements/{id} | ID | Текущее состояние, completion при наличии |
| GET /v1/transfer-commands/{command_id} | ID команды | Сохранённый результат |
| PUT /v1/agreements/{id}/cancellation | без тела и query | canceled, changed |
| POST /v1/agreements/{id}/completion | summary (1–1000), rating (1–5) | completed, completion, changed |

### Ошибки ЛР4

| Причина | HTTP | code |
| --- | --- | --- |
| Некорректный ввод | 400 | invalid_request, invalid_demo_user, invalid_id, query_not_allowed, body_not_allowed |
| Нет прав | 403 | forbidden |
| Нет объекта | 404 | not_found |
| Нет согласия | 409 | approval_required |
| Устаревшая ревизия | 409 | stale_revision |
| Слот занят / чужой | 409 | slot_occupied, wrong_slot_owner |
| Совпадение слотов | 409 | partial_overlap, same_slots |
| Повтор ID с другими параметрами | 409 | command_conflict |
| Запрещённый переход | 409 | invalid_transition |
| Временный конфликт | 503 | transaction_retryable |
| Не подтверждён commit | 503 | commit_unconfirmed |
| Внутренний сбой | 500 | internal_error |

Ошибки ЛР3 A подробно описаны в [api-contract.md](api-contract.md). Поиск B: 400 invalid_body/invalid_query/invalid_actor, 404 not_found, 405 method_not_allowed, 503 storage_unavailable, 500 internal_error.

### Проверочные запросы

На свежей фикстуре:

```bash
curl -i -X POST -H 'X-Demo-User: learner' -H 'Content-Type: application/json' \
  -d '{"command_id":"transfer-1","proposal_id":"proposal-1","expected_revision":1}' \
  http://127.0.0.1:8080/v1/agreements/agreement-1/transfers
curl -i -H 'X-Demo-User: learner' http://127.0.0.1:8080/v1/agreements/agreement-1
psql "$SKILLSWAP_DATABASE_URL" -c "SELECT * FROM reservations WHERE agreement_id='agreement-1';"
```

Ожидаются active, revision 2 и резервы slot-3/slot-4. Для отдельных сценариев на свежих фикстурах: `bash requests/engagements.sh`, `bash requests/completion.sh`, `bash requests/cancellation.sh`. Последние два проверяют HTTP и БД; перед каждым восстановите чистую фикстуру.

## Тестирование и CI

```bash
test -z "$(gofmt -l .)"
go build ./...
go test ./...
go vet ./...
go test -race ./...
docker compose exec -T postgres createdb -U skillswap skillswap_test
export SKILLSWAP_TEST_DATABASE_URL='postgres://skillswap:skillswap@127.0.0.1:5432/skillswap_test?sslmode=disable'
go test -race -tags=integration -count=1 ./...
```

GitHub Actions (`.github/workflows/ci.yml`) запускает проверки и PostgreSQL 17 service. Интеграционные тесты создают и удаляют собственные схемы; отсутствие БД — ошибка. Фактический успешный прогон сдаваемого commit необходимо подтвердить ссылкой на CI.

## Ограничения

- ЛР3 и ЛР4 используют отдельные демо-состояния; ЛР4 создаётся фикстурами.
- X-Demo-User не является защищённой аутентификацией.
- Поиск предложений реализован как обработчик, но не зарегистрирован в изученном cmd/api/main.go.
- HTTP-адаптер внешней зависимости и самостоятельная роль C ЛР4 не подтверждены архивами.
- Перенос не поддерживает частичное совпадение старых и новых слотов; предложения переноса и согласия создаются фикстурами, отдельные HTTP-команды их создания не обнаружены.
- Итоговая интеграция, успешный CI и полный набор ссылок требуют подтверждения.

## Вклад и сдача

ФИО в таблицах заполняются командой. Для каждого участника добавить ссылки на Issue и Review, отсутствующие PR, ограничения и сведения об использовании AI. В исходной документации указано применение Codex для роли D и AI для роли B ЛР4.

| Участник | Issue | Review | Использование AI |
| --- | --- | --- | --- |
| ФИО | TODO | TODO | TODO |
| ФИО | TODO | TODO | TODO |
| ФИО | TODO | TODO | TODO |
| ФИО | TODO | TODO | TODO |
