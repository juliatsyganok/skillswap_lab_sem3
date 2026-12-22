# SkillSwap

> **Состояние проекта:** по итогам выполнения лабораторных работ № 1–6.

Командный учебный проект по разработке сервиса на Go для обмена навыками между пользователями.

**Командные договорённости ЛР1:** распределение ответственности и доменные контракты приведены в разделе ЛР1.

[API-контракт проекта](api-contract.md).

## Состояние проекта

Реализованные компоненты ЛР1–ЛР4 объединены в `main` (PR [#23](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/23), `55a668b`). База ЛР3 для ЛР4: `4ab537d`; исходная реализация переноса: `8a21fc5`. В коммите `be1600e` в `main` также вошла интеграция предложений, откликов и профилей с PostgreSQL. Внешняя HTTP-зависимость C вошла в `main` через PR [#25](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/25). Редактирование описания предложения с проверкой версии объединено в `main` через PR [#27](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/27).

ЛР5–6 объединены в `main`: рекомендации и ограничение конкурентной нагрузки — PR [#28](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/28), сквозной бизнес-сценарий — [#29](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/29), gRPC-ранжирование — [#30](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/30), инфраструктура и жизненный цикл — [#31](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/31). Исправления замечаний №32–37 объединены через PR [#38](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/38), `f04b5ea`. На этом коммите 22.12.2026 успешно выполнены локальные проверки, интеграционные тесты PostgreSQL, сквозная приёмка и замеры workers.

## Технологии

Go 1.27.1, PostgreSQL 17 (postgres:17-alpine), pgx v5.13.0, net/http, JSON, gRPC, Protocol Buffers, Docker Compose, GitHub Actions.

## ЛР1. Доменные контракты

| Участник | Ответственность | Реализация | PR |
| --- | --- | --- | --- |
| [@juliatsyganok](https://github.com/juliatsyganok) | Matching, доменная модель | Типы и ошибки, сопоставление предложений, тесты | [#1](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/1), [#5](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/5) |
| [@Dev1lan](https://github.com/Dev1lan) | Поиск релевантных предложений | Discovery | [#8](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/8) |
| [@Pavel-d6](https://github.com/Pavel-d6) | Проверка допустимости отклика | Response, проверки откликов | [#7](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/7) |
| [@kontar0](https://github.com/kontar0) | Фиксация результатов согласования | Agreement | [#4](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/4) |

## ЛР2. Композиция и состояние

| Участник | Ответственность | Реализация | PR |
| --- | --- | --- | --- |
| [@juliatsyganok](https://github.com/juliatsyganok) | Application-команда | Confirm Service, повторное принятие без повторной записи | [#9](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/9) |
| [@Dev1lan](https://github.com/Dev1lan) | Переходы и инварианты | Agreement Decide, управление переходами | [#14](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/14) |
| [@Pavel-d6](https://github.com/Pavel-d6) | Интеграция и хранилище | Хранение откликов и сценарий принятия | [#13](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/13) |
| [@kontar0](https://github.com/kontar0) | Чтение и совместимость | Учёт подтверждённых договорённостей в Matching и Discovery | [#12](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/12) |

## Изменение контракта ЛР1

`InMemoryOfferStore.GetResponsesByUser` возвращает пустой slice, отличный от nil, если откликов нет; вызывающая сторона может безопасно добавлять элементы в результат. Добавлены `SaveResponse` и `GetResponse` (плюс совместимые с `response.Repo` методы `Save`/`Load`); сохранение заменяет отклик с тем же ID, а чтение отсутствующего ID возвращает `ErrNotFound`. Данные выдаются как значения, а объекты хранилищ независимы. В `agreement.Service` повторное подтверждение уже принятого отклика теперь возвращает сохранённый статус без повторной записи.

## Сценарий demo

Сначала отклик pending у обеих сторон. Подтверждение переводит его в accepted и оставляет одну запись. Повторное подтверждение — no-op с одной записью. Чтение возвращает accepted.

## ЛР3. HTTP API

| Участник | Роль | Реализация | PR / commit |
| --- | --- | --- | --- |
| [@Pavel-d6](https://github.com/Pavel-d6) | A | Команда принятия и чтение состояния, проверка прав | `4ab537d` |
| [@juliatsyganok](https://github.com/juliatsyganok) | B | Поиск предложений, DTO, фильтрация, пагинация и тесты | [#17](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/17) |
| [@Dev1lan](https://github.com/Dev1lan) | C — HTTP-зависимость | Интерфейс и конфигурация клиента внешнего справочника | — |
| [@kontar0](https://github.com/kontar0) | D | HTTP runtime, middleware, shutdown, атомарное подтверждение | [#20](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/20) |


### HTTP runtime и интеграция (D)

```bash
SKILLSWAP_STORAGE_MODE=memory go run ./cmd/api
curl -i http://127.0.0.1:8080/healthz
```

`GET /healthz` возвращает `200 OK` и сгенерированный сервером `X-Request-ID`.
Бизнес-маршруты подключаются через функцию регистрации в `cmd/api/main.go`.
Для них middleware принимает ровно один `X-Demo-User` с ID длиной 1–64 символа.
Первый символ — латинская буква или цифра. Далее также допустимы `_` и `-`.
При отсутствующем или неверном заголовке возвращается `400` с кодом
`invalid_demo_user` до маршрутизации. С корректным заголовком неизвестный
путь или метод получает стандартный ответ `ServeMux` (404 или 405).
Заголовок задаёт учебного пользователя. Любой клиент может его подставить,
поэтому права на действие проверяет use case.

В режиме in-memory данные создаются при запуске. Ученик `learner` предлагает Python и ищет Go.
`author` и `mentor` предлагают Go и ищут Python. Из пяти активных предложений
`offer-1` принадлежит `author`, остальные принадлежат `mentor`. Отклик
`response-1` от `learner` на `offer-1` начинается в `pending`. Перезапуск
сбрасывает память к этим фикстурам. Гарантия атомарности действует между
запросами к одному процессу.

### Стыки с A, B и C

- **A.** В callback `httpapp.NewServer` зарегистрировать команду и GET
  результата. Actor доступен через `httpapp.ActorID(r.Context())`. После
  проверки зависимости вызвать
  `deps.Agreement.AcceptContext(r.Context(), actor, responseID)`. Результат
  содержит отклик, `changed` и ошибку. `changed=true` только у вызова,
  который сохранил переход. GET читает `deps.Responses.GetResponse`.
- **B.** В том же callback зарегистрировать выдачу. Профили доступны через
  `deps.Profiles`, поиск через `deps.Discovery` и `deps.Matching`. Поиск и
  команда работают на одном экземпляре хранилища.
- **C.** Адаптер получает `deps.Config.UpstreamURL`, общий
  `deps.HTTPClient` и `deps.Config.UpstreamMaxBody`. Клиент возвращает
  3xx адаптеру без редиректа. Передавать `r.Context()` через весь вызов
  зависимости. Сетевой вызов заканчивается до атомарной записи.

`agreement.Store` теперь требует `UpdateResponse` и `UpdateOffer`. Другие
реализации этого интерфейса должны выполнить чтение, решение и запись под
общей для экземпляра store блокировкой или в одной транзакции PostgreSQL. Вызовы ЛР2 `Accept`, `Reject` и
`SetOfferStatus` продолжают работать через эту границу.

### Проверки D

```bash
go test -v ./internal/agreement -run 'TestConcurrentAcceptOnSharedStore|TestAcceptCanceledLeavesResponsePending'
go test -v ./internal/httpapp -run 'TestServe'
go test -race ./...
```

Конкурентный тест выполняет 32 вызова через два сервиса с одним store.
Ожидается ровно один `changed=true` и один сохранённый отклик `accepted`.
Во временной копии разрыв блокировки между чтением и решением привёл
к 32 переходам вместо одного даже под `-race`. После восстановления
атомарной границы тест снова прошёл.

Тесты остановки запускают настоящий HTTP-сервер и удерживают запрос
до начала shutdown. В штатном случае ответ приходит с `204`. При
превышении grace period соединение закрывается и контекст запроса отменяется.

### Команда и состояние (A)

Маршруты, DTO и таблица ошибок — в [api-contract.md](api-contract.md).

| Маршрут | Use case | Прежнее правило / новая часть | Автор |
| --- | --- | --- | --- |
| `PUT /v1/engagements/{id}/acceptance` | `agreement.Engagements.Accept` → `Service.AcceptContext` | ЛР2 `Decide` (права автора, переход, no-op повтора); новое — вызов справочника до перехода, `changed` | A |
| `GET /v1/engagements/{id}` | `agreement.Engagements.Get` | Новое: чтение общего store, доступ только участникам | A |

```bash
go run ./cmd/directory
SKILLSWAP_STORAGE_MODE=memory go run ./cmd/api
./requests/engagements.sh
./requests/directory.sh
go test -v ./internal/engagementapi ./cmd/api
```

Справочник предложений — внешний HTTP-сервис `cmd/directory`. Клиент
`agreement.HTTPDirectory` подключается в `registerEngagements` в `cmd/api/main.go`.
В `httpapp.Dependencies.Responses` теперь требуется также `GetOffer`
(тип `agreement.EngagementReader`).

## ЛР4. PostgreSQL и транзакции

| Участник | Роль | Реализация | PR / commit |
| --- | --- | --- | --- |
| [@juliatsyganok](https://github.com/juliatsyganok) | A | Перенос резервов, проверка ревизии, command_id, PostgreSQL и HTTP API | `8a21fc5` |
| [@Pavel-d6](https://github.com/Pavel-d6) | B | Отмена, освобождение резервов, rollback и конкурентные проверки | `7b9db3d` |
| [@Dev1lan](https://github.com/Dev1lan) | C — редактирование с проверкой версии | Защита от устаревшего редактирования (зона ответственности) | — |
| [@kontar0](https://github.com/kontar0) | D | Завершение, результат обмена, освобождение резервов, интеграционные проверки | [#19](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/19) |

### Бизнес-правила и переходы

| Команда | Actor | Исходное состояние | Результат / отказ |
| --- | --- | --- | --- |
| Перенос | Любой участник; оба согласовали предложение | active, актуальная ревизия | active, новые резервы, revision + 1; иначе конфликт |
| Отмена | Любой участник | active | canceled, резервов нет, revision + 1 |
| Завершение | Любой участник | active | completed, результат и оценка второго участника, резервов нет, revision + 1 |
| Оценка второй стороны | Участник, ещё не поставивший оценку | completed | Новая персональная оценка, changed=true; ревизия и резервы неизменны |
| Повтор отмены / своей оценки | Участник | Соответствующее терминальное состояние | Сохранённый результат, changed=false; другое значение оценки — 409 rating_conflict |
| Чтение | Участник | Любое | Текущее состояние; чужой объект запрещён |

Активная договорённость имеет два резерва, терминальная — ни одного. Слот не может быть занят дважды. Перенос требует двух согласий, соответствия владельцев слотов и актуальной ревизии. Повтор идентичного command_id возвращает исторический результат без записи; изменение параметров под тем же ID запрещено. Терминальный переход не обращается новым переносом. Миграция 007 создаёт `agreement_ratings`: одна оценка от каждого участника за договорённость, только в адрес второго участника. Репутация в рекомендациях — округлённое среднее полученных оценок. Старые `result_rating` остаются в истории завершения, но не учитываются в репутации, поскольку автор этих оценок неизвестен.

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

### Подробные проверки завершения (D)

| Операция | Инвариант | Проверка | Участник |
| --- | --- | --- | --- |
| Завершение | Терминальный статус, результат и снятие двух резервов фиксируются вместе | Успех, чтение через новый пул, отказ после удаления резервов, повтор, права, ограничения схемы | D |
| Перенос и завершение | Завершение снимает актуальные резервы. Перенос после завершения отклоняется | Оба порядка на отдельных соединениях, ожидание подтверждается через `pg_blocking_pids` | A/D |
| Отмена и завершение | Первый терминальный переход сохраняется, второй отклоняется | Оба порядка с настоящими application-командами на отдельных соединениях | B/D |
| Ожидание блокировки | Запрос укладывается в бюджет, после снятия блокировки допустимая команда проходит | Удержание строки другой транзакцией, таймаут и успешный повтор | D |

Порядок блокировок и таблица HTTP-ошибок описаны в [контракте API](api-contract.md).

### Отмена договорённости (B)

Реализация отмены (B) продолжает общую реализацию A/D из `a9aec03`.
`PUT /v1/agreements/{id}/cancellation` позволяет любой из двух сторон отменить
активную договорённость. Тело и query не принимаются; actor определяется
через `X-Demo-User`. Статус `canceled`, увеличение ревизии и освобождение
двух текущих резервов фиксируются одной транзакцией PostgreSQL.
Повтор участником возвращает `changed: false`, не увеличивает ревизию и
не освобождает слоты повторно. Завершённую договорённость отменить нельзя.

Для самой операции отмены используются таблицы миграций `001`/`002`; полный запуск приложения требует всех восьми миграций и фикстур по инструкции ниже. На свежей демо-фикстуре:

```bash
bash requests/cancellation.sh
```

Скрипт проверяет HTTP-ответы, чтение состояния и строки PostgreSQL. Он
переносит, затем отменяет `agreement-1`; для повторного запуска используйте
новую демо-БД по инструкции выше.

| Операция | Инвариант | Проверка | Участник |
| --- | --- | --- | --- |
| Отмена | `active` имеет два резерва, `canceled` — ни одного; чужие договорённости не меняются | Обе стороны, права до/после отмены, отсутствие, повтор, чтение новым пулом, повтор после занятия освобождённых слотов другим объектом | B |
| Откат отмены | Ошибка после DELETE сохраняет статус, ревизию и оба старых резерва | SQL-триггер вызывает отказ перед UPDATE; отдельное соединение проверяет исходное состояние | B |
| Отмена и перенос | Отмена снимает актуальные резервы, перенос не воскрешает отменённую договорённость | Оба порядка через отдельные соединения; `pg_blocking_pids` подтверждает ожидание | A/B |
| Отмена и завершение | Только один из терминальных переходов фиксируется | Оба порядка, повтор отмены, итоговые строки и отсутствие резервов | B/D |
| Ожидание отмены | Бюджет ограничивает ожидание; после освобождения блокировки допустимый повтор работает | Удержание строки другой транзакцией, timeout, проверка отсутствия изменений, повтор | B |

Проверки B входят в общий `go test -race -tags=integration -count=1 ./...`
с `SKILLSWAP_TEST_DATABASE_URL`; отсутствие БД является ошибкой.
Протокол A/D и прежние маршруты сохранены.

### Интеграция общего состояния с PostgreSQL

В режиме с `SKILLSWAP_DATABASE_URL` профили, предложения, отклики, договорённости и резервы используют одну БД. `PostgresAgreementStore` обслуживает чтение предложений и откликов и атомарное подтверждение; `PostgresProfileStore` предоставляет чтение профилей для Matching и Discovery. При подтверждении отклика создаются договорённость и два резерва в одной транзакции; повтор не создаёт вторую договорённость. Без URL запуск запрещён, кроме явно выбранного режима `SKILLSWAP_STORAGE_MODE=memory` (без маршрутов операций ЛР4).

Автор интеграции — [@juliatsyganok](https://github.com/juliatsyganok); исходные коммиты `944afa8`, `0da1817`.

### Редактирование предложения с версией (C)

В PostgreSQL-режиме владелец читает редакцию через `GET /v1/offers/{id}`
и сохраняет описание через `PUT /v1/offers/{id}`. Оба маршрута используют
`X-Demo-User`; чужому пользователю возвращается 403, отсутствующему объекту — 404.

```json
{"expected_version":1,"description":"Обучение Go по выходным"}
```

Описание обязательно, допускается пустая строка для очистки и максимум 2000
символов. Другие поля, query и служебные значения в JSON запрещены.
GET возвращает `description` и `version`, успешный PUT — сохранённую редакцию
и новую версию. Запоздавшая правка получает `409 version_conflict`; после
конфликта нужно перечитать объект и согласовать правку, а не автоматически
подставлять свежую версию в старый запрос.

Миграция `005_offer_version.sql` добавляет описание, положительную версию и
триггер увеличения версии для всех UPDATE предложения, включая прежнюю
команду изменения статуса. В транзакции редактора строка блокируется,
проверяются владелец и версия, затем выполняется условная запись. Порядок
совместим с подтверждением отклика: редактор блокирует только предложение,
подтверждение — отклик, предложение, слоты; обратного захвата отклика нет.

Описание — поясняющий текст объявления. Оно не меняет навык, формат,
участников или согласованные слоты существующей договорённости. Операции
A/B/D и GET договорённости не читают описание предложения; скрытой замены
их условий при правке нет. После `commit_unconfirmed` или потери ответа
клиент перечитывает предложение и сверяет данные перед новым сохранением.

Проверки `internal/offeredit` на PostgreSQL включают две редакции одной
версии через разные соединения с подтверждённым ожиданием блокировки,
права, отсутствие, сохранность первой правки, откат, timeout, чтение новым
пулом, legacy-команду статуса, сохранность договорённости и HTTP-сценарий.
Они входят в общий интеграционный шаг CI; без URL БД тесты завершаются ошибкой.
Воспроизводимые запросы: `bash requests/offer-version.sh` на свежей фикстуре.

## Запуск

Команды рассчитаны на Bash/WSL. Требуются Git, Go, Docker Compose, psql, curl и jq; для `make accept-mvp` также Make.

```bash
git clone https://github.com/juliatsyganok/skillswap_lab_sem3.git
cd skillswap_lab_sem3
git switch main
go mod download
go build ./...
```

Демонстрация ЛР2: `go run ./cmd/demo`. Для HTTP-сценария ЛР3 без БД запустите в одном терминале `go run ./cmd/directory`, а в другом — `unset SKILLSWAP_DATABASE_URL` и `SKILLSWAP_STORAGE_MODE=memory go run ./cmd/api`. Перезапуск API сбрасывает in-memory фикстуры. Проверка: `curl -i http://127.0.0.1:8080/healthz` и `curl -i http://127.0.0.1:8081/healthz`.

### Запуск MVP через Docker Compose

```bash
docker compose up -d --build --wait --wait-timeout 120
curl -fsS http://127.0.0.1:8080/livez
curl -fsS http://127.0.0.1:8080/readyz
curl -fsS -H 'X-Demo-User: learner' 'http://127.0.0.1:8080/v1/recommendations?skill=go'
docker compose down
```

Compose ждёт PostgreSQL и запускает одноразовый сервис `migrate`. API и справочник стартуют после его успешного завершения. Ranking доступен по gRPC внутри сети Compose. API и PostgreSQL публикуются на loopback. Порты можно изменить через `SKILLSWAP_HTTP_PORT` и `SKILLSWAP_POSTGRES_HOST_PORT`.

Мигратор применяет SQL по порядку. Параллельные запуски сериализуются через advisory lock, а записи о выполненных файлах сохраняются в `skillswap_migrations` в той же транзакции. Compose загружает фикстуры при первом развёртывании. Для БД без фикстур задайте `SKILLSWAP_SEED_DEMO=false` перед запуском. Обычный `docker compose down` сохраняет именованный том PostgreSQL.

Для запуска приложений вне Compose задайте им `SKILLSWAP_DATABASE_URL` и выполните `go run ./cmd/migrate`. Аргумент `-seed` загружает демоданные.

Для БД с ранее применёнными вручную миграциями укажите проверенный номер последней миграции при первом запуске мигратора. Например, для миграций 001–005 и загруженных ранее фикстур выполните `go run ./cmd/migrate -baseline=5`. В Compose сначала выполните `docker compose up -d --wait postgres` и `docker compose run --build --rm --no-deps migrate -baseline=5`, затем запустите стек с `SKILLSWAP_SEED_DEMO=false`. Перед миграцией 006 проверьте, что в существующей базе нет нескольких откликов одного пользователя на одно предложение.

### Проверки жизненного цикла

У API и справочника `GET /livez` и прежний `GET /healthz` проверяют HTTP-процесс. `GET /readyz` в режиме PostgreSQL отвечает `503` при разрыве связи с БД и снова `200` после её восстановления. Пробы доступны без `X-Demo-User`. При остановке ranking API использует локальное ранжирование. После запуска ranking общий gRPC-клиент переподключается автоматически. Проверка контейнера ranking использует стандартный gRPC Health Checking Protocol.

По SIGTERM API и справочник закрывают listener, ожидают активные HTTP-запросы и закрывают оставшиеся соединения по истечении срока. Затем процессы освобождают пулы PostgreSQL. API также закрывает gRPC-канал и простаивающие HTTP-соединения справочника. Ranking сначала публикует статус `NOT_SERVING`, затем завершает активные RPC и использует принудительную остановку по таймауту. Таймауты по умолчанию составляют 5 секунд. Для настройки используйте `SKILLSWAP_SHUTDOWN_TIMEOUT`, `DIRECTORY_SHUTDOWN_TIMEOUT` и `SKILLSWAP_RANKING_SHUTDOWN_TIMEOUT`.

### Сквозная приёмка

Требуются Docker Compose, Bash, curl и jq. Запустите `make accept-mvp` или `bash scripts/accept-mvp.sh`. Сценарий использует отдельный проект Compose и автоматически выданные порты. Он проверяет следующие сценарии.

- Ошибка миграции блокирует запуск API и справочника. После устранения причины стек стартует.
- Публикация, рекомендации, отклик, права, повтор подтверждения и чтение договорённости.
- При недоступном справочнике отклик остаётся pending. После восстановления автор может его подтвердить.
- При недоступном ranking API использует fallback. После восстановления снова отвечает ranking.
- При остановке PostgreSQL API и справочник остаются живы, а readiness меняется с 200 на 503 и обратно. API продолжает работать в том же процессе.
- API, справочник и ranking штатно останавливаются с кодом 0. После пересоздания контейнеров договорённость и брони сохраняются.

По завершении сценарий удаляет свой проект вместе с его тестовым томом. Go-тесты отдельно проверяют дедлайны и отмену проб, ожидание активных HTTP-запросов и RPC при остановке, принудительное завершение по таймауту и закрытие простаивающих HTTP-соединений. Интеграционные тесты мигратора проверяют параллельный запуск, откат схемы и фикстур, обновление старой базы и сохранение пользовательских изменений при повторном запуске.

### MVP. От публикации до договорённости

Запустите стек Compose с фикстурами. При запуске без Compose используйте одну БД для `go run ./cmd/directory` и `go run ./cmd/api`.

В новом терминале выполните команды по порядку. В примере предложение создаётся с версией 1. В клиенте берите актуальную версию из выдачи и идентификатор договорённости из ответа на подтверждение.

```bash
url=http://127.0.0.1:8080/v1
curl -fsS -H 'X-Demo-User: author' -H 'Content-Type: application/json' -d '{"id":"mvp","skill":"go","format":"online","level":"advanced"}' "$url/offers"
curl -fsS -H 'X-Demo-User: learner' "$url/offers?skill=go"
curl -fsS -H 'X-Demo-User: learner' -H 'Content-Type: application/json' -d '{"id":"reply","offer_version":1,"author_slot_id":"mvp-author","learner_slot_id":"mvp-learner"}' "$url/offers/mvp/responses"
curl -fsS -X PUT -H 'X-Demo-User: author' "$url/engagements/reply/acceptance"
curl -fsS -H 'X-Demo-User: learner' "$url/agreements/agreement-reply"
```

Итогом будет активная договорённость с двумя забронированными слотами. Повтор подтверждения вернёт `changed=false`. Для проверки отката, конкуренции и прав запустите `go test -race -tags=integration -count=1 ./cmd/api` с переменной `SKILLSWAP_TEST_DATABASE_URL`, указывающей на тестовую PostgreSQL. Каждый тест создаёт и удаляет свою схему.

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
| `SKILLSWAP_MAX_ACTIVE` | `16` | Максимум активных бизнес-запросов на экземпляр API |
| `SKILLSWAP_MAX_QUEUE` | `32` | Максимум ожидающих бизнес-запросов |
| `SKILLSWAP_REC_WORKERS` | `4` | Максимум параллельных задач получения признаков на запрос |
| `SKILLSWAP_REC_BATCH_SIZE` | `10` | Размер пакета авторов |
| `SKILLSWAP_REC_WINDOW` | `100` | Максимум кандидатов до ранжирования |
| `SKILLSWAP_RANKING_ADDR` | `127.0.0.1:9090` | Адрес gRPC-сервиса ранжирования |
| `SKILLSWAP_RANKING_TIMEOUT` | `500ms` | Таймаут gRPC-вызова в пределах `SKILLSWAP_COMMAND_TIMEOUT` |
| `SKILLSWAP_RANKING_FALLBACK` | `true` | Разрешить локальный fallback при недоступности или некорректном ответе ranking |

`SIGINT` или `SIGTERM` закрывает listener и запускает ожидание активных
запросов. По истечении срока процесс закрывает оставшиеся соединения,
пишет ошибку в журнал и выходит с кодом 1. Журнал JSON содержит ID, метод,
шаблон маршрута, статус и длительность. Для запроса без совпадения
пишется `unmatched`.

| Переменная | По умолчанию | Назначение |
| --- | --- | --- |
| `SKILLSWAP_STORAGE_MODE` | postgres | postgres или явный memory (только демо) |
| `SKILLSWAP_DATABASE_URL` | не задана | Обязательна для postgres, запрещена для memory |
| `SKILLSWAP_TEST_DATABASE_URL` | не задана | Отдельная БД для интеграционных тестов |

Внешняя зависимость C запускается командой `go run ./cmd/directory`; по умолчанию она слушает `127.0.0.1:8081`. Адрес можно изменить через `DIRECTORY_ADDR`, а в API — через `SKILLSWAP_UPSTREAM_URL`. Учебные режимы отказа переключаются через `PUT /admin/mode/{ok,missing,error,slow,large}`; совместный сценарий проверяет `requests/directory.sh`.

## HTTP API

Бизнес-маршруты используют X-Demo-User; это учебная идентификация, не аутентификация.

| Метод и путь | Вход | Результат |
| --- | --- | --- |
| GET /healthz, GET /livez | — | 200, X-Request-ID |
| GET /readyz | — | 200 при готовности, 503 при недоступности PostgreSQL или в режиме memory |
| PUT /v1/engagements/{id}/acceptance | без тела и query | Состояние отклика, changed |
| GET /v1/engagements/{id} | без тела и query | Состояние отклика |
| `GET /v1/offers` | `skill`, `limit` (1–50, default 20), `offset` (>=0, default 0) | `items`, `limit`, `offset` |
| `POST /v1/offers` | ID, навык, формат, уровень | Созданное предложение |
| `POST /v1/offers/{id}/responses` | ID отклика, offer_version, ID слотов | Созданный отклик |
| `GET /v1/offers/{id}` | Владелец, без тела и query | Предложение, description, version |
| `PUT /v1/offers/{id}` | expected_version, description | Сохранённое описание и новая version |
| `GET /v1/recommendations` | `skill`, `limit` (1–50, default 20), `offset` (>=0, default 0) | `items`, `limit`, `offset`, `partial`, `fallback` |
| POST /v1/agreements/{id}/transfers | command_id, proposal_id, expected_revision | agreement_id, status, revision, initiator_slot_id, partner_slot_id, command_id |
| GET /v1/agreements/{id} | ID | Текущее состояние, completion при наличии |
| GET /v1/transfer-commands/{command_id} | ID команды | Сохранённый результат |
| PUT /v1/agreements/{id}/cancellation | без тела и query | canceled, changed |
| POST /v1/agreements/{id}/completion | summary (1–1000), rating (1–5) | completed, completion.ratings (кто кого оценил), changed |

### Ошибки ЛР4

| Причина | HTTP | code |
| --- | --- | --- |
| Некорректный ввод | 400 | invalid_request, invalid_demo_user, invalid_id, query_not_allowed, body_not_allowed |
| Нет прав | 403 | forbidden |
| Нет объекта | 404 | not_found |
| Нет согласия | 409 | approval_required |
| Устаревшая ревизия | 409 | stale_revision |
| Изменение уже поставленной оценки | 409 | rating_conflict |
| Слот занят / чужой | 409 | slot_occupied, wrong_slot_owner |
| Совпадение слотов | 409 | partial_overlap, same_slots |
| Повтор ID с другими параметрами | 409 | command_conflict |
| Запрещённый переход | 409 | invalid_transition |
| Временный конфликт | 503 | transaction_retryable |
| Не подтверждён commit | 503 | commit_unconfirmed |
| Внутренний сбой | 500 | internal_error |

Ошибки ЛР3 A подробно описаны в [api-contract.md](api-contract.md). Поиск B: 400 invalid_body/invalid_query/invalid_actor, 404 not_found, 405 method_not_allowed, 503 storage_unavailable, 500 internal_error.

### Проверочные запросы

В режиме PostgreSQL на свежих фикстурах можно проверить поиск и подтверждение:

```bash
curl -i -H 'X-Demo-User: learner' http://127.0.0.1:8080/v1/offers
curl -i -X PUT -H 'X-Demo-User: author' http://127.0.0.1:8080/v1/engagements/response-1/acceptance
curl -i -H 'X-Demo-User: author' http://127.0.0.1:8080/v1/agreements/agreement-response-1
psql "$SKILLSWAP_DATABASE_URL" -c "SELECT id, status, agreement_id FROM responses WHERE id='response-1';"
```

Ожидается `accepted`, одна новая договорённость и два резерва. Повтор PUT возвращает `changed=false`.

На свежей фикстуре:

```bash
curl -i -X POST -H 'X-Demo-User: learner' -H 'Content-Type: application/json' \
  -d '{"command_id":"transfer-1","proposal_id":"proposal-1","expected_revision":1}' \
  http://127.0.0.1:8080/v1/agreements/agreement-1/transfers
curl -i -H 'X-Demo-User: learner' http://127.0.0.1:8080/v1/agreements/agreement-1
psql "$SKILLSWAP_DATABASE_URL" -c "SELECT * FROM reservations WHERE agreement_id='agreement-1';"
```

Ожидаются active, revision 2 и резервы slot-3/slot-4. Для отдельных сценариев на свежих фикстурах: `bash requests/engagements.sh`, `bash requests/directory.sh`, `bash requests/completion.sh`, `bash requests/cancellation.sh`. Сценарий `directory.sh` требует запущенные `cmd/api` и `cmd/directory`; последние два проверяют HTTP и БД, перед каждым восстановите чистую фикстуру.

## ЛР5–6. Рекомендации, конкурентность и микросервисы

| Участник | Роль | Реализация | PR |
| --- | --- | --- | --- |
| [@Pavel-d6](https://github.com/Pavel-d6) | A | Публикация, отклик, подтверждение, проверка версии и прав, PostgreSQL | [#29](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/29) |
| [@juliatsyganok](https://github.com/juliatsyganok) | B | Рекомендации, пакетное получение признаков, workers, ограничение активных запросов и очереди | [#28](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/28) |
| [@Dev1lan](https://github.com/Dev1lan) | C | gRPC-сервис ранжирования, клиент, проверка ответа и fallback | [#30](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/30) |
| [@kontar0](https://github.com/kontar0) | D | Compose, миграции, readiness, shutdown, сквозная приёмка и CI | [#31](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/31) |

### Рекомендации и конкурентность (B)

Обычная выдача `GET /v1/offers` сохраняет прежний порядок. `GET /v1/recommendations` сначала отбирает допустимые предложения в ограниченное детерминированное окно (100 по умолчанию), затем получает признаки, ранжирует кандидатов и применяет пагинацию. Профили и репутация запрашиваются пакетами по уникальным ID авторов; разные предложения одного автора сохраняются в выдаче. Отсутствие обязательного профиля исключает кандидата, отсутствие необязательной репутации не исключает его. Неполные признаки обозначаются `partial`, использование локального ранжирования — `fallback`.

Варианты получения признаков: последовательное чтение пакетов (`workers=1`) и ограниченное параллельное чтение (`workers>1`). Второй вариант уменьшает задержку одиночного запроса, но увеличивает конкуренцию за соединения. Контекст запроса ограничивает ожидание и выполнение операций; после отмены сервис дожидается завершения запущенных задач. При изменении размера окна, пакета, пула или профиля нагрузки выбор workers необходимо проверить повторно.

Глобальный admission limiter ограничивает активные бизнес-запросы (16) и очередь (32) на экземпляр API. При заполнении возвращается 503 `backend_overloaded`; отмена ожидания освобождает место. Пробы здоровья не занимают эти места. Лимит workers действует внутри запроса и не заменяет глобальный лимит или пул БД (16 открытых, до 8 простаивающих соединений). При нескольких экземплярах API суммарные лимиты увеличиваются.

### Замеры workers

Замеры выполнены 22.12.2026 на `f04b5ea`, Intel Core i7-12700H (20 логических процессоров), WSL2, Go 1.27.1, PostgreSQL 17.12 в Docker. Изолированная схема: 100 авторов, предложений и полученных оценок; окно 100, пакет 10, бюджет 2 с, пул 16/8. Три серии по 120 запросов после прогрева для каждой конфигурации, без `-race`. Всего 3600 измеряемых запросов, 0 ошибок. В таблице — медианы трёх серий.

| Workers | Клиенты | p50, мс | p95, мс | Успешных запросов/с | Пик обращений | Пик соединений |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | 1 | 11.356 | 14.077 | 83.37 | 1 | 1 |
| 2 | 1 | 6.768 | 8.497 | 142.73 | 2 | 2 |
| 4 | 1 | 6.134 | 8.020 | 158.61 | 4 | 4 |
| 8 | 1 | 5.746 | 7.620 | 164.44 | 8 | 8 |
| 16 | 1 | 14.216 | 18.365 | 67.86 | 10 | 10 |
| 1 | 8 | 17.506 | 20.161 | 447.05 | 8 | 8 |
| 2 | 8 | 14.670 | 28.531 | 441.82 | 16 | 16 |
| 4 | 8 | 14.031 | 28.218 | 491.00 | 32 | 16 |
| 8 | 8 | 16.636 | 29.340 | 409.20 | 64 | 16 |
| 16 | 8 | 18.557 | 30.398 | 363.90 | 79 | 16 |

При одном клиенте четыре workers увеличивают RPS на 90,2% и снижают p95 на 43,0% относительно последовательного режима. При восьми клиентах четыре workers дают наибольший измеренный медианный RPS (491 против 447,05), но p95 возрастает на 40,0%. При 8 и 16 workers конкурентная пропускная способность падает. Сохранено значение `SKILLSWAP_REC_WORKERS=4` как компромисс; если приоритетом станет p95 при конкурентной нагрузке, следует повторно рассмотреть один worker.

Замер выполняет полный Search с одинаковым локальным ранжированием, без HTTP, gRPC и admission. Пик обращений включает ожидание пула; пик соединений оценивается выборкой. При 16 workers на один запрос приходится не более 10 пакетов. Результаты не являются измерением пропускной способности всего HTTP API. Методика: [docs/recommendation-benchmark.md](docs/recommendation-benchmark.md), исходные серии: [docs/benchmarks/workers.csv](docs/benchmarks/workers.csv).

```bash
go test -tags=integration -run '^TestRecommendationWorkersMeasurement$' -count=1 -v ./cmd/api
```

Требуется `SKILLSWAP_TEST_DATABASE_URL` отдельной тестовой БД.

### Микросервис ранжирования (gRPC, C)

Отдельный процесс `cmd/ranking` реализует gRPC-контракт [proto/ranking/v1/ranking.proto](proto/ranking/v1/ranking.proto) (`internal/rankingpb`, сервис `ranking.v1.RankingService/Rank`) и стандартный gRPC healthcheck (`grpc.health.v1.Health`). Backend создаёт один переиспользуемый `*grpc.ClientConn` при старте и закрывает его после завершения активных HTTP-обработчиков.

### Запуск сервиса ранжирования

```bash
go run ./cmd/ranking
```

Переменные `cmd/ranking`: `SKILLSWAP_RANKING_ADDR` (по умолчанию `127.0.0.1:9090`), `SKILLSWAP_RANKING_SHUTDOWN_TIMEOUT` (по умолчанию `5s`). Повторная генерация gRPC-кода (при установленных `protoc`, `protoc-gen-go`, `protoc-gen-go-grpc`):

```bash
protoc --proto_path=proto/ranking/v1 \
  --go_out=internal/rankingpb --go_opt=paths=source_relative \
  --go-grpc_out=internal/rankingpb --go-grpc_opt=paths=source_relative \
  proto/ranking/v1/ranking.proto
```

### Правило ранжирования и пример изменения порядка

`internal/ranking.Score` вычисляет балл кандидата по признакам, переданным в `RankRequest`:

- `mutual_skills * 20` — взаимное совпадение навыков (основной фактор обмена);
- `skill_level * 10` — уровень предлагаемого навыка (`1` beginner, `2` intermediate, `3` advanced);
- `exact_format ? +8 : 0` — точное совпадение предпочтительного формата;
- `reputation != nil ? (*reputation * 5 + 2) : 0` — наличие и величина репутации автора; при отсутствии репутации (`nil`) кандидат остаётся в выдаче с `0` за репутацию;
- при равенстве баллов порядок детерминированно разрешается по `id` по возрастанию.

Пример смены порядка: кандидаты `offer-11` (`skill_level=3, mutual=1, exact=true, reputation=4`, балл `80`), `offer-12` (`skill_level=2, mutual=2, exact=true, reputation=3`, балл `85`) и `offer-13` (`skill_level=1, mutual=1, exact=false, reputation=nil`, балл `30`) вместо порядка ID `11, 12, 13` ранжируются в `offer-12, offer-11, offer-13` (а в `LocalRanker` при недоступном сервисе `offer-11` с более высоким `skill_level` оказывается выше `offer-12`).

### Проверка ответа, таймауты, отмена и fallback

- `GRPCRanker` ограничивает каждый RPC таймаутом `SKILLSWAP_RANKING_TIMEOUT` внутри родительского контекста запроса и передаёт `x-request-id` в gRPC metadata.
- Успешный RPC проверяется на точную перестановку всех переданных ID (отклоняются неизвестные, дублирующиеся, пропущенные и лишние ID).
- При недоступности `ranking`, истечении RPC-таймаута или повреждённой перестановке при включённом `SKILLSWAP_RANKING_FALLBACK=true` срабатывает детерминированный `LocalRanker` и выставляется `fallback: true`; при `SKILLSWAP_RANKING_FALLBACK=false` возвращается `502 invalid_ranking` или `503 ranking_unavailable`.
- Отмена входного HTTP-запроса или исчерпание общего бюджета `SKILLSWAP_COMMAND_TIMEOUT` прекращает RPC без подмены ответа fallback-ом (`503 request_canceled` / `504 request_timeout`).
- Сквозная проверка запуска `cmd/ranking` + `cmd/api` с падением и восстановлением `ranking`: `bash requests/ranking.sh`.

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

GitHub Actions (`.github/workflows/ci.yml`) запускает Go-проверки с PostgreSQL 17 и отдельную задачу `accept-mvp` на Docker Compose. Интеграционные тесты создают и удаляют собственные схемы. [История запусков CI](https://github.com/juliatsyganok/skillswap_lab_sem3/actions).

### Итоги проверок 22.12.2026

Проверенный коммит `f04b5ea` в `main`.

| Проверка | Результат |
| --- | --- |
| gofmt, go build, go test, go vet | Успешно |
| go test -race -count=1 ./... | Успешно |
| go test -race -tags=integration -count=1 -v ./... | Успешно, PostgreSQL 17.12 |
| Запуск Compose, livez, readyz, offers, recommendations | HTTP 200; ranking без fallback |
| make accept-mvp | accept-mvp passed |
| Замеры workers без -race | PASS, 3600 запросов, 0 ошибок |

Сквозная приёмка подтвердила блокировку запуска при ошибке миграции, публикацию и подтверждение, восстановление directory, ranking и PostgreSQL, штатную остановку и сохранение данных после пересоздания контейнеров. Текущий статус удалённого CI следует проверять по ссылке выше.

### Исправления по итогам проверки

| Замечание | Исправление | Проверка |
| --- | --- | --- |
| [#32](https://github.com/juliatsyganok/skillswap_lab_sem3/issues/32) | Персональные оценки второй стороны, репутация по полученным оценкам | Интеграционные тесты оценок и репутации |
| [#33](https://github.com/juliatsyganok/skillswap_lab_sem3/issues/33) | Новый отклик после отмены с сохранением истории | Повторный отклик, поиск и рекомендации |
| [#34](https://github.com/juliatsyganok/skillswap_lab_sem3/issues/34) | Контекст чтения и ограничение пула БД | Блокировка таблицы, тайм-аут |
| [#35](https://github.com/juliatsyganok/skillswap_lab_sem3/issues/35) | Проверки конкурентного переноса и отката | TestTransferSharedSlot, TestTransferRollbackAfterDelete |
| [#36](https://github.com/juliatsyganok/skillswap_lab_sem3/issues/36) | Сравнение числа workers и документирование результатов | TestRecommendationWorkersMeasurement |
| [#37](https://github.com/juliatsyganok/skillswap_lab_sem3/issues/37) | Явный режим хранения, отказ запуска без DSN, memory не готов | Тесты конфигурации и readiness |

Исправления кода объединены в PR [#38](https://github.com/juliatsyganok/skillswap_lab_sem3/pull/38).

### Повторный отклик после отмены и бюджет чтения

После отмены договорённости старый отклик остаётся доступен по своему ID. Повтор с тем же ID возвращает исторический отклик; для новой попытки нужен новый ID и актуальная версия предложения. Миграция 008 помечает отклики отменённых договорённостей и исключает их из ограничения уникальности и фильтра подтверждённых откликов. Для остальных откликов прежнее ограничение сохраняется. Обычный поиск и рекомендации снова показывают подходящее предложение после отмены.

Чтения PostgreSQL в HTTP-поиске используют контекст запроса; истечение бюджета возвращает 504 `request_timeout`. Пул backend ограничен 16 открытыми и 8 простаивающими соединениями на экземпляр.

### Режим хранения (#37)

API по умолчанию требует PostgreSQL. Отсутствие DSN, неизвестный режим или недоступная при запуске БД приводят к ненулевому коду выхода. Явный режим memory не сохраняет данные и возвращает 503 на `/readyz`, 200 на `/livez`. Compose использует postgres.

## Ограничения

- В режиме PostgreSQL используется общая БД; исходные демонстрационные договорённости, предложения, отклики и профили загружаются фикстурами. Создание предложений и откликов доступно через HTTP API в режиме PostgreSQL.
- X-Demo-User не является защищённой аутентификацией.
- Редактор предложения меняет только описание. Навык, формат, стороны и условия переноса этим маршрутом не редактируются. Договорённости не читают описание предложения при выдаче своего состояния.
- Перенос не поддерживает частичное совпадение старых и новых слотов; предложения переноса и согласия создаются фикстурами, отдельные HTTP-команды их создания не входят в описанный API.
