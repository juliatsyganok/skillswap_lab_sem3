package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"skillswap/internal/offeredit"
)

type OfferEditor interface {
	Get(context.Context, string, string) (offeredit.Offer, error)
	Update(context.Context, offeredit.Command) (offeredit.Offer, error)
}

type OfferEditHandler struct {
	Service  OfferEditor
	Actor    ActorFunc
	LogError func(context.Context, error)
}

func (h *OfferEditHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/offers/{id}", h.get)
	mux.HandleFunc("PUT /v1/offers/{id}", h.update)
}

func (h *OfferEditHandler) input(w http.ResponseWriter, r *http.Request) (string, bool) {
	actor, ok := h.Actor(r.Context())
	if !ok || !agreementIDFormat.MatchString(actor) {
		writeError(w, 400, "invalid_demo_user", "Укажите корректный X-Demo-User")
		return "", false
	}
	if !agreementIDFormat.MatchString(r.PathValue("id")) {
		writeError(w, 400, "invalid_id", "Некорректный ID предложения")
		return "", false
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		writeError(w, 400, "query_not_allowed", "Маршрут не принимает query-параметры")
		return "", false
	}
	return actor, true
}

func (h *OfferEditHandler) get(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.input(w, r)
	if !ok {
		return
	}
	hasBody, err := hasRequestBody(r)
	if err != nil || hasBody {
		writeError(w, 400, "body_not_allowed", "GET не принимает тело")
		return
	}
	o, err := h.Service.Get(r.Context(), r.PathValue("id"), actor)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, 200, o)
}

func (h *OfferEditHandler) update(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.input(w, r)
	if !ok {
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		writeError(w, 415, "unsupported_media_type", "Ожидается application/json")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16384)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var cmd *offeredit.Command
	if err := dec.Decode(&cmd); err != nil || cmd == nil {
		writeError(w, 400, "invalid_request", "Некорректный JSON")
		return
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		writeError(w, 400, "invalid_request", "Ожидается один JSON-объект")
		return
	}
	cmd.ID, cmd.ActorID = r.PathValue("id"), actor
	if !cmd.Valid() {
		writeError(w, 400, "invalid_request", "Укажите положительную версию и описание до 2000 символов")
		return
	}
	o, err := h.Service.Update(r.Context(), *cmd)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, 200, o)
}

func (h *OfferEditHandler) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, offeredit.ErrInvalidRequest):
		writeError(w, 400, "invalid_request", "Некорректная редакция предложения")
	case errors.Is(err, offeredit.ErrNotFound):
		writeError(w, 404, "not_found", "Предложение не найдено")
	case errors.Is(err, offeredit.ErrForbidden):
		writeError(w, 403, "forbidden", "Редактирование доступно владельцу")
	case errors.Is(err, offeredit.ErrVersionConflict):
		writeError(w, 409, "version_conflict", "Предложение изменено; перечитайте данные")
	case errors.Is(err, offeredit.ErrRetryable):
		if h.LogError != nil {
			h.LogError(r.Context(), err)
		}
		writeError(w, 503, "transaction_retryable", "Временный отказ БД")
	case errors.Is(err, offeredit.ErrCommitUnconfirmed):
		if h.LogError != nil {
			h.LogError(r.Context(), err)
		}
		writeError(w, 503, "commit_unconfirmed", "Перечитайте состояние перед повтором")
	default:
		if h.LogError != nil {
			h.LogError(r.Context(), err)
		}
		writeError(w, 500, "internal_error", "Внутренняя ошибка")
	}
}
