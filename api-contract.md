# API-контракт SkillSwap (ЛР3)

Общие правила (identity, request ID, бюджеты, shutdown) — в README, раздел D.
Здесь — маршруты участника A. Остальные участники дополняют свои разделы.

## A. Подтверждение договорённости и чтение её состояния

Договорённость — это отклик (`Response`) на предложение (`Offer`). Она создаётся
фикстурой при запуске: `response-1` от `learner` на `offer-1` автора `author`,
статус `pending`.

### Общий вход

| Что | Правило |
| --- | --- |
| Actor | Только `X-Demo-User` (middleware D). JSON и query не могут назначить actor |
| `{id}` в пути | `^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`, иначе `400 invalid_id` |
| Query | Запрещены любые параметры (включая пустой `?`) → `400 query_not_allowed` |
| Тело | Запрещено на обоих маршрутах; читается не больше 1 байта → `400 body_not_allowed` |

Неверный вход отклоняется до вызова use case и не меняет состояние.

### `PUT /v1/engagements/{id}/acceptance`

Автор предложения подтверждает отклик. PUT выбран потому, что команда
устанавливает известное итоговое состояние `accepted`; идемпотентность
обеспечивает use case, а не метод.

Порядок: чтение договорённости → ранний отказ не-автору (без сети) →
справочник предложений (зависимость C) → атомарный переход
`pending → accepted` под блокировкой store (`AcceptContext`, D).

```bash
curl -i -X PUT -H 'X-Demo-User: author' http://127.0.0.1:8080/v1/engagements/response-1/acceptance
```

`200 OK`:

```json
{"id":"response-1","offer_id":"offer-1","author_id":"author","learner_id":"learner","status":"accepted","changed":true}
```

Повтор при неизменных условиях — no-op: тот же ответ с `"changed":false`,
новой записи нет. Если условия изменились (например, предложение закрыто),
повтор получает предметный отказ по таблице ниже.

### `GET /v1/engagements/{id}`

Читает тот же store, что меняет команда. Ничего не пишет и зависимость не
вызывает. Доступно участникам: автору предложения и автору отклика.

```bash
curl -i -H 'X-Demo-User: learner' http://127.0.0.1:8080/v1/engagements/response-1
```

`200 OK`:

```json
{"id":"response-1","offer_id":"offer-1","author_id":"author","learner_id":"learner","status":"accepted"}
```

`status`: `pending` | `accepted` | `rejected`. Отсутствие договорённости — это
предметная ошибка `404 engagement_not_found`, а не начальное состояние:
договорённости не возникают «пустыми», их создаёт фикстура.

### DTO

Публикуются только `id`, `offer_id`, `author_id`, `learner_id`, `status`
(и `changed` у команды). Навыки, формат и статус предложения не публикуются.

### Ошибки

Форма: `{"code":"engagement_not_found","message":"Договорённость не найдена"}`.
Причины сопоставляются через `errors.Is`, поэтому обёрнутые ошибки сохраняют
статус и code. Внутренний `err.Error()` пишется только в журнал вместе с
`request_id`.

| Причина | Статус | code |
| --- | --- | --- |
| Нет / неверный `X-Demo-User` | 400 | `invalid_demo_user` |
| Неверный `{id}` | 400 | `invalid_id` |
| Есть query | 400 | `query_not_allowed` |
| Непустое тело | 400 | `body_not_allowed` |
| Отклик не найден (`domain.ErrNotFound`) | 404 | `engagement_not_found` |
| Справочник не знает предложение (`ErrOfferMissing`, режим `missing`) | 404 | `offer_not_found` |
| Подтверждает не автор предложения (`ErrNotOfferAuthor`) | 403 | `not_offer_author` |
| Читает не участник (`ErrNotParticipant`) | 403 | `not_participant` |
| Справочник: предложение неактивно (`ErrOfferUnavailable`) | 409 | `offer_unavailable` |
| Переход запрещён: отклик `rejected`, предложение `closed` (`ErrInvalidTransition`) | 409 | `invalid_transition` |
| Справочник: 5xx, сеть, неверный/большой ответ, чужой ID (`ErrDirectoryFailed`, режимы `error`, `large`) | 502 | `dependency_failed` |
| Истёк бюджет запроса (`context.DeadlineExceeded`, режим `slow`) | 504 | `dependency_timeout` |
| Клиент отменил запрос (`context.Canceled`) | 503 | `request_canceled` (доставка не гарантируется) |
| Прочее | 500 | `internal_error` |

Неизвестный путь или метод получает стандартный ответ `ServeMux` 404/405 —
это исключение из JSON-формата.

### Стык с C: `agreement.OfferDirectory`

```go
type OfferDirectory interface {
	OfferInfo(ctx context.Context, offerID string) (agreement.OfferInfo, error)
}
type OfferInfo struct { ID string; Active bool }
```

Адаптер C обязан: передавать `ctx` в запрос; на 404 возвращать ошибку,
оборачивающую `domain.ErrNotFound`; на 5xx, сетевую ошибку, превышение лимита
тела или невалидный JSON — оборачивающую `agreement.ErrDirectoryFailed`;
на истечение ctx — оборачивающую `ctx.Err()`. `OfferInfo.ID` сверяет и A.
В `cmd/api` используется `agreement.HTTPDirectory`, который обращается к
`GET {SKILLSWAP_UPSTREAM_URL}/v1/offers/{id}`. Демонстрационный сервер
запускается командой `go run ./cmd/directory`.

## ЛР4 — завершение договорённости

`POST /v1/agreements/{id}/completion` с заголовком `X-Demo-User`. Инициатор и партнёр могут завершить договорённость. Тело — JSON с `summary` (1–1000 символов после удаления крайних пробелов) и целочисленным `rating` от 1 до 5.

- `active → completed`. В одной транзакции удаляются оба текущих резерва, сохраняются `summary` и `rating`, ревизия увеличивается на 1. Ответ 200, `changed: true`, после commit.
- `completed → completed`. После проверки входа и прав повтор возвращает сохранённый результат с `changed: false`. Ревизия и первая запись сохраняются и при другом валидном теле запроса.
- `canceled → отказ`. Состояние сохраняется, ответ 409 `invalid_transition`.

`GET /v1/agreements/{id}` доступен обеим сторонам, читает статус и резервы из одного снимка и возвращает объект `completion` у завершённой договорённости. Идентификаторы слотов у терминальных состояний пустые. Пример ответа команды:

```json
{
  "agreement_id": "agreement-1",
  "status": "completed",
  "revision": 2,
  "initiator_slot_id": "",
  "partner_slot_id": "",
  "command_id": "",
  "completion": {"summary": "Skill exchange complete", "rating": 5},
  "changed": true
}
```

| Причина | HTTP | code |
| --- | --- | --- |
| Некорректный заголовок demo identity | 400 | `invalid_demo_user` |
| Некорректный JSON или данные | 400 | `invalid_request` |
| Договорённость отсутствует | 404 | `not_found` |
| Вызывающий пользователь не участник | 403 | `forbidden` |
| Терминальный статус запрещает команду | 409 | `invalid_transition` |
| Исчерпан бюджет до commit или временный SQL-отказ | 503 | `transaction_retryable` |
| Исход commit не подтверждён | 503 | `commit_unconfirmed` |
| Внутренний сбой или нарушение инварианта | 500 | `internal_error` |

После `commit_unconfirmed` или потери ответа перечитайте состояние через GET. Если оно ещё активно, можно повторить ту же команду. При `transaction_retryable` допустим повтор с новым бюджетом. Сервер использует общий таймаут запроса, по умолчанию 2 секунды, включая получение соединения и ожидание блокировки.

Перенос, завершение и отмена используют `READ COMMITTED`. Сначала блокируется строка `agreements`, после неё перенос блокирует своё предложение, затем слоты блокируются по возрастанию ID. После ожидания проверяются права и актуальный статус. Если перенос завершился первым, завершение снимает два новых резерва и обе команды возвращают успех. Если завершение прошло первым, новый перенос отклоняется. Повтор уже применённого переноса по прежнему `command_id` возвращает исторический ответ без записи. При конкуренции с отменой разрешён только первый терминальный переход.

## ЛР4 — отмена договорённости (B)

`PUT /v1/agreements/{id}/cancellation` устанавливает известное конечное
состояние. Actor берётся из middleware `X-Demo-User`; отменять может инициатор
или партнёр. Согласие второго участника для отмены не требуется.
ID соответствует `^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`, иначе `400 invalid_id`.
Любой query (включая пустой `?`) даёт `400 query_not_allowed`.
Тело не требуется и запрещено: непустое тело даёт `400 body_not_allowed`,
проверка читает максимум один байт, в том числе без Content-Length.
Неверный вход не вызывает application-команду.

| Состояние | Результат |
| --- | --- |
| `active` | Статус `canceled`, ревизия +1, оба текущих резерва удалены, `changed: true` |
| `canceled` | После проверки прав сохранённый статус и ревизия, `changed: false`, записи нет |
| `completed` | `409 invalid_transition`, результат завершения сохраняется |

```bash
curl -i -X PUT -H 'X-Demo-User: learner' \
  http://127.0.0.1:8080/v1/agreements/agreement-1/cancellation
```

Ответ `200 OK`, JSON после подтверждённого commit:

```json
{"agreement_id":"agreement-1","status":"canceled","revision":2,"initiator_slot_id":"","partner_slot_id":"","command_id":"","changed":true}
```

`GET /v1/agreements/{id}` читает то же состояние PostgreSQL. Другие ошибки
соответствуют общей таблице ЛР4: `404 not_found`, `403 forbidden`,
`503 transaction_retryable`, `503 commit_unconfirmed`, `500 internal_error`.
Внутренняя причина остаётся в журнале с request ID.

Транзакция `READ COMMITTED` блокирует строку договорённости, проверяет права
и актуальный статус, читает текущие резервы, блокирует их слоты по ID,
удаляет оба резерва и обновляет статус/ревизию. Все SQL выполняются через
один tx, сетевых вызовов внутри нет. Ошибка до commit откатывает изменения.
Схема `001` уже допускает `canceled`; ограничение `002` исключает наличие
результата завершения у отменённой договорённости.

Допустимые последовательные исходы конфликта с переносом:

- Перенос первый: обе команды успешны, отмена удаляет новые резервы;
  ревизия увеличивается дважды, финальный статус `canceled`.
- Отмена первая: новый перенос получает `409 invalid_transition`, резервов нет.
- Повтор ранее выполненного переноса с тем же command ID возвращает
  исторический ответ переноса согласно контракту A, ничего не записывает
  и не воскрешает договорённость. Актуальный статус проверяется через GET.
- При конкуренции с завершением только первый терминальный переход успешен;
  второй получает `409 invalid_transition`. Два повтора отмены дают один эффект.

Отмена адресуется стабильным ID договорённости и относится к её актуальным
условиям; ожидаемая ревизия и отдельный command ID не требуются. После потери
ответа или `commit_unconfirmed` безопасны чтение GET и повтор той же отмены.
Повтор не удаляет уже переиспользованные другим объектом слоты.

Первичный ключ резерва запрещает двойное занятие слота, FK проверяет владельца и существование связей, UNIQUE даёт максимум один резерв на участника договорённости. CHECK ограничивает состояния, ревизию и допустимый результат. Наличие ровно двух соответствующих резервов у активной договорённости и отсутствие резервов после завершения обеспечивает протокол записи под блокировкой договорённости.

## ЛР5–6. Ранжирование рекомендаций по gRPC (`ranking.v1.RankingService`)

Контракт описан в [proto/ranking/v1/ranking.proto](proto/ranking/v1/ranking.proto).

- `Rank(RankRequest) returns (RankResponse)` принимает уникальный список кандидатов (`id`, `skill_level`, `mutual_skills`, `exact_format`, опциональный `reputation`) и возвращает `ranked_ids` — точную перестановку входных `id`.
- Повторяющийся или пустой `id` в запросе отклоняется со статусом `INVALID_ARGUMENT`.
- Клиент (`internal/recommendation.GRPCRanker`) переиспользует один `*grpc.ClientConn`, ставит RPC-таймаут (`SKILLSWAP_RANKING_TIMEOUT`) не больше бюджета входного контекста и передаёт `x-request-id` в metadata.
- Если входной контекст отменён (`context.Canceled` / `context.DeadlineExceeded`), fallback не вызывается: запрос завершается с `503 request_canceled` или `504 request_timeout`.
- Если сам `ranking` недоступен, превысил RPC-таймаут или вернул некорректную перестановку (неизвестный, дублирующийся, пропущенный или лишний ID), политика SkillSwap (`SKILLSWAP_RANKING_FALLBACK=true`) возвращает детерминированный `LocalRanker` порядок с `fallback: true`; при `SKILLSWAP_RANKING_FALLBACK=false` возвращаются `502 invalid_ranking` или `503 ranking_unavailable`.
- Исходы `partial: true, fallback: false` (удалённый ranking выполнен при неполных признаках) и `partial: false, fallback: true` (признаки полные, использован локальный fallback) различимы в JSON-ответе `GET /v1/recommendations`.
