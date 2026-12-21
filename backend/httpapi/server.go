// Package httpapi exposes the authenticated management API and public health
// endpoint. It contains no direct dependency on fused Mihomo packages beyond
// the narrow engine interface.
package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/egress"
	"github.com/aceaura/model-surge-proxy/backend/httpapi/adminweb"
	"github.com/aceaura/model-surge-proxy/backend/kernel/engine"
	"github.com/aceaura/model-surge-proxy/backend/node"
	"github.com/aceaura/model-surge-proxy/backend/probe"
	"github.com/aceaura/model-surge-proxy/backend/redact"
	"github.com/aceaura/model-surge-proxy/backend/ringlog"
	"github.com/aceaura/model-surge-proxy/backend/settings"
	"github.com/aceaura/model-surge-proxy/backend/subscription"
	"github.com/aceaura/model-surge-proxy/backend/usage"
)

type Subscriptions interface {
	List(context.Context) ([]subscription.View, error)
	Get(context.Context, string) (subscription.View, error)
	Create(context.Context, subscription.Subscription) (subscription.View, error)
	Update(context.Context, string, subscription.Patch) (subscription.View, error)
	Refresh(context.Context, string) (subscription.View, error)
	Delete(context.Context, string) error
}

type Nodes interface {
	List(context.Context, string, string, string) ([]node.View, error)
	Delay(context.Context, string, []string) (map[string]node.DelayResult, error)
}

type Egresses interface {
	List(context.Context) ([]egress.View, error)
	Get(context.Context, string) (egress.View, error)
	Create(context.Context, egress.Egress) (egress.View, error)
	Update(context.Context, string, egress.Patch) (egress.View, error)
	Delete(context.Context, string) error
	Test(context.Context, string) (egress.TestResult, error)
	Endpoint(context.Context, string, bool) (egress.Endpoint, error)
	ReassignPorts(context.Context) (int, error)
	CheckTarget(context.Context, string, string, int64) (probe.FetchResult, error)
	CheckGeo(context.Context, string) (egress.GeoInfo, error)
}

type Settings interface {
	Get(context.Context) (settings.Settings, error)
	Put(context.Context, settings.Settings) error
}

type Usage interface {
	Summary(context.Context, usage.Filter) (usage.Summary, error)
	Trend(context.Context, usage.Filter, string) ([]usage.Bucket, error)
	ByEgress(context.Context, usage.Filter) ([]usage.Group, error)
	BySubscription(context.Context, usage.Filter) ([]usage.Group, error)
}

type Deps struct {
	AdminKey      string
	CORSOrigins   []string
	Kernel        engine.Engine
	Subscriptions Subscriptions
	Nodes         Nodes
	Egresses      Egresses
	Settings      Settings
	Usage         Usage
}

func NewServer(deps Deps) http.Handler {
	h := handler(deps)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.health)
	admin := http.NewServeMux()
	admin.HandleFunc("GET /admin/kernel/status", h.kernelStatus)
	admin.HandleFunc("GET /admin/subscriptions", h.listSubscriptions)
	admin.HandleFunc("POST /admin/subscriptions", h.createSubscription)
	admin.HandleFunc("GET /admin/subscriptions/{id}", h.getSubscription)
	admin.HandleFunc("PUT /admin/subscriptions/{id}", h.updateSubscription)
	admin.HandleFunc("DELETE /admin/subscriptions/{id}", h.deleteSubscription)
	admin.HandleFunc("POST /admin/subscriptions/{id}/refresh", h.refreshSubscription)
	admin.HandleFunc("GET /admin/subscriptions/{id}/nodes", h.listNodes)
	admin.HandleFunc("POST /admin/subscriptions/{id}/delay", h.delayNodes)
	admin.HandleFunc("GET /admin/egresses", h.listEgresses)
	admin.HandleFunc("POST /admin/egresses", h.createEgress)
	admin.HandleFunc("POST /admin/egresses/{id}/check", h.checkEgress)
	admin.HandleFunc("POST /admin/egresses/reassign-ports", h.reassignEgressPorts)
	admin.HandleFunc("GET /admin/egresses/{id}", h.getEgress)
	admin.HandleFunc("PUT /admin/egresses/{id}", h.updateEgress)
	admin.HandleFunc("DELETE /admin/egresses/{id}", h.deleteEgress)
	admin.HandleFunc("POST /admin/egresses/{id}/test", h.testEgress)
	admin.HandleFunc("GET /admin/egresses/{id}/endpoint", h.egressEndpoint)
	admin.HandleFunc("GET /admin/logs", h.listLogs)
	admin.HandleFunc("GET /admin/settings", h.getSettings)
	admin.HandleFunc("PUT /admin/settings", h.putSettings)
	admin.HandleFunc("GET /admin/usage/summary", h.usageSummary)
	admin.HandleFunc("GET /admin/usage/trend", h.usageTrend)
	admin.HandleFunc("GET /admin/usage/egresses", h.usageEgresses)
	admin.HandleFunc("GET /admin/usage/subscriptions", h.usageSubscriptions)
	admin.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeCode(w, apperr.NotFound, "route not found")
	})
	mux.Handle("/admin/", requireKey(deps.AdminKey, admin))
	mux.Handle("/", adminweb.Handler(deps.AdminKey))
	return withCORS(withRequestLog(mux), deps.CORSOrigins)
}

type handler Deps

type kernelStatus struct {
	State          string     `json:"state"`
	Version        string     `json:"version,omitempty"`
	LastError      string     `json:"last_error,omitempty"`
	StartedAt      *time.Time `json:"started_at,omitempty"`
	EgressCount    int        `json:"egress_count"`
	ListeningCount int        `json:"listening_count"`
}

func statusView(status engine.Status) kernelStatus {
	return kernelStatus{State: status.State, Version: status.Version, LastError: redact.Text(status.LastError),
		StartedAt: status.StartedAt, EgressCount: status.EgressCount, ListeningCount: status.ListeningCount}
}

func (h handler) health(w http.ResponseWriter, _ *http.Request) {
	status := statusView(h.Kernel.Status())
	if status.State == engine.StateReady {
		writeJSON(w, http.StatusOK, status)
		return
	}
	writeJSON(w, http.StatusServiceUnavailable, status)
}

func (h handler) kernelStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, statusView(h.Kernel.Status()))
}

func decodeBody(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeCode(w, apperr.InvalidJSON, "request body is not valid json or exceeds 1MB: "+redact.Error(err))
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		writeCode(w, apperr.InvalidJSON, "request body must contain exactly one JSON value")
		return false
	}
	return true
}

func withRequestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/admin/logs" {
			next.ServeHTTP(w, r)
			return
		}
		started := time.Now()
		wrapped := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(wrapped, r)
		level := ringlog.LevelInfo
		if wrapped.status >= 400 {
			level = ringlog.LevelWarn
		}
		ringlog.Push(level, "http", fmt.Sprintf("%s %s -> %d (%s)", r.Method, r.URL.Path, wrapped.status, time.Since(started).Round(time.Millisecond)))
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
