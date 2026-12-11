package httpapi

import (
	"net/http"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/egress"
)

type egressRequest struct {
	Name           string  `json:"name"`
	SubscriptionID string  `json:"subscription_id"`
	NodeName       string  `json:"node_name"`
	Username       string  `json:"username"`
	Password       *string `json:"password"`
	Enabled        bool    `json:"enabled"`
}

func (r egressRequest) value() egress.Egress {
	value := egress.Egress{Name: r.Name, SubscriptionID: r.SubscriptionID, NodeName: r.NodeName,
		Username: r.Username, Enabled: r.Enabled}
	if r.Password != nil {
		value.Password = *r.Password
	}
	return value
}

func (r egressRequest) patch() egress.Patch {
	return egress.Patch{Name: r.Name, SubscriptionID: r.SubscriptionID, NodeName: r.NodeName,
		Username: r.Username, Password: r.Password, Enabled: r.Enabled}
}

func (h handler) listEgresses(w http.ResponseWriter, r *http.Request) {
	values, err := h.Egresses.List(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"egresses": values})
}

func (h handler) getEgress(w http.ResponseWriter, r *http.Request) {
	value, err := h.Egresses.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"egress": value})
}

func (h handler) createEgress(w http.ResponseWriter, r *http.Request) {
	var request egressRequest
	if !decodeBody(w, r, &request) {
		return
	}
	created, err := h.Egresses.Create(r.Context(), request.value())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"egress": created})
}

func (h handler) updateEgress(w http.ResponseWriter, r *http.Request) {
	var request egressRequest
	if !decodeBody(w, r, &request) {
		return
	}
	updated, err := h.Egresses.Update(r.Context(), r.PathValue("id"), request.patch())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"egress": updated})
}

func (h handler) deleteEgress(w http.ResponseWriter, r *http.Request) {
	if err := h.Egresses.Delete(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h handler) testEgress(w http.ResponseWriter, r *http.Request) {
	result, err := h.Egresses.Test(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h handler) egressEndpoint(w http.ResponseWriter, r *http.Request) {
	reveal := r.URL.Query().Get("reveal") == "true"
	endpoint, err := h.Egresses.Endpoint(r.Context(), r.PathValue("id"), reveal)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, endpoint)
}

// reassignEgressPorts migrates all existing egresses into the saved port
// range. Old endpoints stop working once listeners are rebuilt.
func (h handler) reassignEgressPorts(w http.ResponseWriter, r *http.Request) {
	reassigned, err := h.Egresses.ReassignPorts(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reassigned": reassigned})
}

// checkEgress runs an on-demand website/speed/geolocation probe through one
// egress for the testing page. kind=site|speed returns the fetch metrics,
// kind=geo returns public-IP geolocation.
func (h handler) checkEgress(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Kind     string `json:"kind"`
		URL      string `json:"url"`
		MaxBytes int64  `json:"max_bytes"`
	}
	if !decodeBody(w, r, &request) {
		return
	}
	id := r.PathValue("id")
	switch request.Kind {
	case "geo":
		info, err := h.Egresses.CheckGeo(r.Context(), id)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, info)
	case "", "site", "speed":
		maxBytes := request.MaxBytes
		if maxBytes == 0 {
			if request.Kind == "speed" {
				maxBytes = 10 << 20
			} else {
				maxBytes = 256 << 10
			}
		}
		result, err := h.Egresses.CheckTarget(r.Context(), id, request.URL, maxBytes)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	default:
		writeCode(w, apperr.InvalidRequest, "kind must be site, speed or geo")
	}
}
