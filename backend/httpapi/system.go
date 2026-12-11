package httpapi

import (
	"net/http"
	"strconv"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/ringlog"
)

func (h handler) listLogs(w http.ResponseWriter, r *http.Request) {
	rawAfter := r.URL.Query().Get("after")
	if rawAfter == "" {
		rawAfter = r.URL.Query().Get("since")
	}
	after, err := nonNegativeInt64(rawAfter)
	if err != nil {
		writeCode(w, apperr.InvalidRequest, "after must be a non-negative integer")
		return
	}
	limit := 200
	if raw := r.URL.Query().Get("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 1000 {
			writeCode(w, apperr.InvalidRequest, "limit must be between 1 and 1000")
			return
		}
	}
	level := r.URL.Query().Get("level")
	if level != "" && level != ringlog.LevelInfo && level != ringlog.LevelWarn && level != ringlog.LevelError {
		writeCode(w, apperr.InvalidRequest, "level must be info, warn, or error")
		return
	}
	entries, next := ringlog.Query(after, level, r.URL.Query().Get("source"), limit)
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "next": next})
}

func nonNegativeInt64(raw string) (int64, error) {
	if raw == "" {
		return 0, nil
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < 0 {
		return 0, strconv.ErrSyntax
	}
	return value, nil
}

func (h handler) getSettings(w http.ResponseWriter, r *http.Request) {
	value, err := h.Settings.Get(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}

func (h handler) putSettings(w http.ResponseWriter, r *http.Request) {
	var request struct {
		AdvertiseHost string `json:"advertise_host"`
		TestURL       string `json:"test_url"`
		EgressPortMin int    `json:"egress_port_min"`
		EgressPortMax int    `json:"egress_port_max"`
	}
	if !decodeBody(w, r, &request) {
		return
	}
	current, err := h.Settings.Get(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	current.AdvertiseHost = request.AdvertiseHost
	current.TestURL = request.TestURL
	if request.EgressPortMin != 0 || request.EgressPortMax != 0 {
		current.EgressPortMin = request.EgressPortMin
		current.EgressPortMax = request.EgressPortMax
	}
	if err := h.Settings.Put(r.Context(), current); err != nil {
		writeError(w, err)
		return
	}
	current, err = h.Settings.Get(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, current)
}
