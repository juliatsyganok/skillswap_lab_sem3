package httpapi

import (
	"errors"
	"io"
	"net/http"
	"regexp"

	"skillswap/internal/transfer"
)

var agreementIDFormat = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

func (h *TransferHandler) cancel(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if !agreementIDFormat.MatchString(id) {
		writeError(w, 400, "invalid_id", "Некорректный ID договорённости")
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		writeError(w, 400, "query_not_allowed", "Маршрут не принимает query-параметры")
		return
	}
	// The actor and path fully identify cancellation. Read at most one byte,
	// including when a chunked request has no Content-Length.
	if r.ContentLength > 0 {
		writeError(w, 400, "body_not_allowed", "Маршрут не принимает тело запроса")
		return
	}
	if r.Body != nil && r.Body != http.NoBody {
		var first [1]byte
		n, err := io.ReadFull(r.Body, first[:])
		if n != 0 || (err != nil && !errors.Is(err, io.EOF)) {
			writeError(w, 400, "body_not_allowed", "Маршрут не принимает тело запроса")
			return
		}
	}
	ctx, cancel := h.context(r)
	defer cancel()
	result, err := h.Service.Cancel(ctx, transfer.CancellationCommand{AgreementID: id, ActorID: actor})
	if err != nil {
		h.writeOperationError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
