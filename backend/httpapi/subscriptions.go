package httpapi

import (
	"net/http"

	"github.com/aceaura/model-surge-proxy/backend/subscription"
)

type subscriptionRequest struct {
	Name            string  `json:"name"`
	URL             *string `json:"url"`
	AutoUpdate      bool    `json:"auto_update"`
	IntervalMinutes int     `json:"interval_minutes"`
}

func (h handler) listSubscriptions(w http.ResponseWriter, r *http.Request) {
	values, err := h.Subscriptions.List(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"subscriptions": values})
}

func (h handler) getSubscription(w http.ResponseWriter, r *http.Request) {
	value, err := h.Subscriptions.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"subscription": value})
}

func (h handler) createSubscription(w http.ResponseWriter, r *http.Request) {
	var request subscriptionRequest
	if !decodeBody(w, r, &request) {
		return
	}
	value := subscription.Subscription{Name: request.Name, AutoUpdate: request.AutoUpdate, IntervalMinutes: request.IntervalMinutes}
	if request.URL != nil {
		value.URL = *request.URL
	}
	created, err := h.Subscriptions.Create(r.Context(), value)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"subscription": created})
}

func (h handler) updateSubscription(w http.ResponseWriter, r *http.Request) {
	var request subscriptionRequest
	if !decodeBody(w, r, &request) {
		return
	}
	updated, err := h.Subscriptions.Update(r.Context(), r.PathValue("id"), subscription.Patch{
		Name: request.Name, URL: request.URL, AutoUpdate: request.AutoUpdate, IntervalMinutes: request.IntervalMinutes,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"subscription": updated})
}

func (h handler) deleteSubscription(w http.ResponseWriter, r *http.Request) {
	if err := h.Subscriptions.Delete(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h handler) refreshSubscription(w http.ResponseWriter, r *http.Request) {
	value, err := h.Subscriptions.Refresh(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"subscription": value})
}

func (h handler) listNodes(w http.ResponseWriter, r *http.Request) {
	values, err := h.Nodes.List(r.Context(), r.PathValue("id"), r.URL.Query().Get("q"), r.URL.Query().Get("type"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": values})
}

func (h handler) delayNodes(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Names []string `json:"names"`
	}
	if !decodeBody(w, r, &request) {
		return
	}
	results, err := h.Nodes.Delay(r.Context(), r.PathValue("id"), request.Names)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}
