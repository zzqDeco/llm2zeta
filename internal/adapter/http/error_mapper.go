package httpadapter

import (
	"encoding/json"
	"net/http"

	"github.com/zzqDeco/llm2zeta/internal/domain"
)

type errorEnvelope struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Type    string `json:"type"`
}

func writeDomainError(w http.ResponseWriter, err error) (int, domain.ErrorCode) {
	domErr := domain.AsError(err)
	status := domErr.HTTPStatus
	if status <= 0 {
		status = http.StatusInternalServerError
	}
	errType := "server_error"
	switch {
	case status == http.StatusUnauthorized:
		errType = "authentication_error"
	case status == http.StatusTooManyRequests:
		errType = "rate_limit_error"
	case status >= 400 && status < 500:
		errType = "invalid_request_error"
	case status == http.StatusBadGateway || status == http.StatusGatewayTimeout:
		errType = "upstream_error"
	}

	writeJSON(w, status, errorEnvelope{
		Error: errorBody{
			Code:    string(domErr.Code),
			Message: domErr.Message,
			Type:    errType,
		},
	})
	return status, domErr.Code
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
