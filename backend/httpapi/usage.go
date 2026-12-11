package httpapi

import (
	"net/http"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/usage"
)

// usageFilter parses start/end (RFC3339, optional) and the egress filter.
// Clients convert 当天/近7天/近30天/全部 into concrete bounds themselves.
func usageFilter(r *http.Request) (usage.Filter, error) {
	var f usage.Filter
	q := r.URL.Query()
	for _, spec := range []struct {
		key string
		dst *time.Time
	}{
		{"start", &f.Start},
		{"end", &f.End},
	} {
		if v := q.Get(spec.key); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				return f, apperr.New(apperr.InvalidRequest, spec.key+" must be RFC3339")
			}
			*spec.dst = t
		}
	}
	f.Egress = q.Get("egress")
	f.Subscription = q.Get("subscription")
	return f, nil
}

func (h handler) usageSummary(w http.ResponseWriter, r *http.Request) {
	f, err := usageFilter(r)
	if err != nil {
		writeError(w, err)
		return
	}
	summary, err := h.Usage.Summary(r.Context(), f)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

// usageTrend buckets by hour or day; the default follows the range span:
// up to 24h uses hour buckets, longer ranges use day buckets.
func (h handler) usageTrend(w http.ResponseWriter, r *http.Request) {
	f, err := usageFilter(r)
	if err != nil {
		writeError(w, err)
		return
	}
	g := r.URL.Query().Get("granularity")
	switch g {
	case "hour", "day":
	case "":
		g = "day"
		if !f.Start.IsZero() && !f.End.IsZero() && f.End.Sub(f.Start) <= 24*time.Hour {
			g = "hour"
		}
	default:
		writeCode(w, apperr.InvalidRequest, "granularity must be hour or day")
		return
	}
	buckets, err := h.Usage.Trend(r.Context(), f, g)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"granularity": g, "buckets": buckets})
}

func (h handler) usageSubscriptions(w http.ResponseWriter, r *http.Request) {
	f, err := usageFilter(r)
	if err != nil {
		writeError(w, err)
		return
	}
	groups, err := h.Usage.BySubscription(r.Context(), f)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"subscriptions": groups})
}

func (h handler) usageEgresses(w http.ResponseWriter, r *http.Request) {
	f, err := usageFilter(r)
	if err != nil {
		writeError(w, err)
		return
	}
	groups, err := h.Usage.ByEgress(r.Context(), f)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"egresses": groups})
}
