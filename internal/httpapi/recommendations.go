package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"skillswap/domain"
	"skillswap/internal/recommendation"
)

type RecommendationSearcher interface {
	Search(context.Context, recommendation.Query) (recommendation.Result, error)
}

type RecommendationsHandler struct {
	service RecommendationSearcher
	actor   func(context.Context) (string, bool)
}

type RecommendationsResponse struct {
	Items    []OfferDTO `json:"items"`
	Limit    int        `json:"limit"`
	Offset   int        `json:"offset"`
	Partial  bool       `json:"partial"`
	Fallback bool       `json:"fallback"`
}

func NewRecommendationsHandler(
	service RecommendationSearcher,
	actor func(context.Context) (string, bool),
) *RecommendationsHandler {
	return &RecommendationsHandler{
		service: service,
		actor:   actor,
	}
}

func (h *RecommendationsHandler) GetRecommendations(
	w http.ResponseWriter,
	r *http.Request,
) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeError(w, 405, "method_not_allowed", "Метод не поддерживается")
		return
	}

	values, err := url.ParseQuery(r.URL.RawQuery)

	if err != nil {
		writeError(w, 400, "invalid_query", "Некорректные параметры")
		return
	}

	query, err := ParseOffersQuery(values)

	if err != nil {
		writeError(w, 400, "invalid_query", "Некорректные параметры")
		return
	}

	actorID, ok := h.actor(r.Context())

	if !ok || actorID == "" {
		writeError(w, 400, "invalid_actor", "Не указан пользователь")
		return
	}

	result, err := h.service.Search(
		r.Context(),
		recommendation.Query{
			ActorID: actorID,
			Skill:   query.Skill,
			Limit:   query.Limit,
			Offset:  query.Offset,
		},
	)

	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			writeError(w, 504, "request_timeout", "Время запроса истекло")

		case errors.Is(err, context.Canceled):
			writeError(w, 503, "request_canceled", "Запрос отменён")

		case errors.Is(err, domain.ErrNotFound):
			writeError(w, 404, "not_found", "Пользователь не найден")

		case errors.Is(err, domain.ErrStorageUnavailable):
			writeError(w, 503, "storage_unavailable", "Хранилище недоступно")

		case errors.Is(err, recommendation.ErrInvalidQuery):
			writeError(w, 400, "invalid_query", "Некорректные параметры")

		case errors.Is(err, recommendation.ErrInvalidRanking):
			writeError(w, 502, "invalid_ranking", "Некорректный ответ ranking")

		case errors.Is(err, recommendation.ErrRankingUnavailable):
			writeError(w, 503, "ranking_unavailable", "Сервис ранжирования недоступен")

		default:
			writeError(w, 500, "internal_error", "Ошибка получения рекомендаций")
		}

		return
	}

	items := make([]OfferDTO, 0, len(result.Items))

	for _, offer := range result.Items {
		items = append(items, ToOfferDTO(offer))
	}

	writeJSON(w, http.StatusOK, RecommendationsResponse{
		Items:    items,
		Limit:    query.Limit,
		Offset:   query.Offset,
		Partial:  result.Partial,
		Fallback: result.Fallback,
	})
}
