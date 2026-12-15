package httpapi

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"skillswap/domain"
)

type Publisher interface {
	Publish(context.Context, domain.Offer) (domain.Offer, bool, error)
	Respond(context.Context, domain.ResponseCommand) (domain.Response, bool, error)
}

var publicationID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

type publication struct {
	ID     string        `json:"id"`
	Skill  string        `json:"skill"`
	Level  domain.Level  `json:"level"`
	Format domain.Format `json:"format"`
}

func RegisterPublication(mux *http.ServeMux, store Publisher, actor func(context.Context) string) {
	mux.HandleFunc("POST /v1/offers", func(w http.ResponseWriter, r *http.Request) {
		var body publication
		if !decodeAgreementCommand(w, r, &body) {
			return
		}
		body.Skill = strings.TrimSpace(body.Skill)
		if !publicationID.MatchString(body.ID) || body.Skill == "" || len(body.Skill) > 256 || strings.ContainsRune(body.Skill, 0) ||
			(body.Format != domain.FormatOnline && body.Format != domain.FormatOffline && body.Format != domain.FormatAny) ||
			(body.Level != "" && body.Level != domain.LevelBeginner && body.Level != domain.LevelIntermediate && body.Level != domain.LevelAdvanced) {
			writeError(w, 400, "invalid_request", "Check id, skill, format and level")
			return
		}
		ctx := r.Context()
		offer, created, err := store.Publish(ctx, domain.Offer{ID: body.ID, AuthorID: actor(ctx), Skill: domain.Skill{Name: body.Skill, Level: body.Level}, Format: body.Format})
		writePublication(w, ToOfferDTO(offer), created, err)
	})
	mux.HandleFunc("POST /v1/offers/{id}/responses", func(w http.ResponseWriter, r *http.Request) {
		var c domain.ResponseCommand
		if !decodeAgreementCommand(w, r, &c) {
			return
		}
		c.OfferID = r.PathValue("id")
		c.UserID = actor(r.Context())
		if !publicationID.MatchString(c.ID) || !publicationID.MatchString(c.OfferID) || !publicationID.MatchString(c.AuthorSlot) || !publicationID.MatchString(c.LearnerSlot) || c.AuthorSlot == c.LearnerSlot || c.OfferVersion < 1 {
			writeError(w, 400, "invalid_request", "Check identifiers, slots and offer_version")
			return
		}
		resp, created, err := store.Respond(r.Context(), c)
		writePublication(w, struct {
			ID          string                `json:"id"`
			OfferID     string                `json:"offer_id"`
			Status      domain.ResponseStatus `json:"status"`
			AgreementID string                `json:"agreement_id,omitempty"`
		}{resp.ID, resp.OfferID, resp.Status, resp.AgreementID}, created, err)
	})
}

func writePublication(w http.ResponseWriter, result any, created bool, err error) {
	switch {
	case err == nil:
		status := http.StatusOK
		if created {
			status = http.StatusCreated
		}
		writeJSON(w, status, result)
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, 404, "not_found", "Profile, offer or slot not found")
	case errors.Is(err, domain.ErrForbidden):
		writeError(w, 403, "forbidden", "Cannot respond to your own offer")
	case errors.Is(err, domain.ErrStaleOffer):
		writeError(w, 409, "stale_offer", "Refresh recommendations")
	case errors.Is(err, domain.ErrDuplicate):
		writeError(w, 409, "duplicate", "Conflicting ID or repeated response")
	case errors.Is(err, domain.ErrInvalidTransition):
		writeError(w, 409, "invalid_slots", "Check slot owners and availability")
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, 504, "timeout", "Request timed out")
	default:
		writeError(w, 503, "storage_unavailable", "Storage unavailable")
	}
}
