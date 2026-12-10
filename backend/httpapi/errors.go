package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/redact"
)

type errorBody struct {
	Code    apperr.Code `json:"code"`
	Message string      `json:"message"`
	Status  int         `json:"status"`
	Refs    []string    `json:"refs,omitempty"`
}

type errorEnvelope struct {
	Error errorBody `json:"error"`
}

var statusByCode = map[apperr.Code]int{
	apperr.Unauthorized:            http.StatusUnauthorized,
	apperr.NotFound:                http.StatusNotFound,
	apperr.AlreadyExists:           http.StatusConflict,
	apperr.InUse:                   http.StatusConflict,
	apperr.InvalidJSON:             http.StatusBadRequest,
	apperr.InvalidRequest:          http.StatusBadRequest,
	apperr.InvalidConfig:           http.StatusBadRequest,
	apperr.SubscriptionFetchFailed: http.StatusBadGateway,
	apperr.KernelUnavailable:       http.StatusServiceUnavailable,
	apperr.StorageError:            http.StatusInternalServerError,
}

func statusOf(code apperr.Code) int {
	if status, exists := statusByCode[code]; exists {
		return status
	}
	return http.StatusInternalServerError
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, err error) {
	code := apperr.CodeOf(err)
	status := statusOf(code)
	message := "internal error"
	var refs []string
	var domain *apperr.Error
	if errors.As(err, &domain) {
		message = redact.Text(domain.Message)
		refs = domain.Refs
	}
	writeJSON(w, status, errorEnvelope{Error: errorBody{Code: code, Message: message, Status: status, Refs: refs}})
}

func writeCode(w http.ResponseWriter, code apperr.Code, message string) {
	writeError(w, apperr.New(code, message))
}
