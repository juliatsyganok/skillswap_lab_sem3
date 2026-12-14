package admission

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
)

func (l *Limiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz", "/livez", "/readyz":
			next.ServeHTTP(w, r)
			return
		}

		release, err := l.Acquire(r.Context())

		if err != nil {
			status := http.StatusServiceUnavailable
			code := "backend_overloaded"
			message := "Сервер перегружен"

			switch {
			case errors.Is(err, context.DeadlineExceeded):
				status = http.StatusGatewayTimeout
				code = "request_timeout"
				message = "Время обработки запроса истекло"

			case errors.Is(err, context.Canceled):
				code = "request_canceled"
				message = "Запрос отменён"
			}

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)

			_ = json.NewEncoder(w).Encode(map[string]string{
				"code":    code,
				"message": message,
			})

			return
		}

		defer release()

		next.ServeHTTP(w, r)
	})
}
