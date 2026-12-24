package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/egress"
	"github.com/aceaura/model-surge-proxy/backend/internal/testkit"
	"github.com/aceaura/model-surge-proxy/backend/node"
	"github.com/aceaura/model-surge-proxy/backend/probe"
	"github.com/aceaura/model-surge-proxy/backend/ringlog"
	"github.com/aceaura/model-surge-proxy/backend/settings"
	"github.com/aceaura/model-surge-proxy/backend/subscription"
)

type fakeSubscriptions struct {
	view    subscription.View
	err     error
	created subscription.Subscription
	updated subscription.Patch
}

func (f *fakeSubscriptions) List(context.Context) ([]subscription.View, error) {
	return []subscription.View{f.view}, f.err
}
func (f *fakeSubscriptions) Get(context.Context, string) (subscription.View, error) {
	return f.view, f.err
}
func (f *fakeSubscriptions) Create(_ context.Context, value subscription.Subscription) (subscription.View, error) {
	f.created = value
	return f.view, f.err
}
func (f *fakeSubscriptions) Update(_ context.Context, _ string, patch subscription.Patch) (subscription.View, error) {
	f.updated = patch
	return f.view, f.err
}
func (f *fakeSubscriptions) Refresh(context.Context, string) (subscription.View, error) {
	return f.view, f.err
}
func (f *fakeSubscriptions) Delete(context.Context, string) error { return f.err }

type fakeNodes struct {
	views   []node.View
	results map[string]node.DelayResult
	err     error
	query   string
	kind    string
	names   []string
}

func (f *fakeNodes) List(_ context.Context, _, query, kind string) ([]node.View, error) {
	f.query, f.kind = query, kind
	return f.views, f.err
}
func (f *fakeNodes) Delay(_ context.Context, _ string, names []string) (map[string]node.DelayResult, error) {
	f.names = append([]string(nil), names...)
	return f.results, f.err
}

type fakeEgresses struct {
	view     egress.View
	err      error
	created  egress.Egress
	updated  egress.Patch
	revealed bool
}

func (f *fakeEgresses) List(context.Context) ([]egress.View, error) {
	return []egress.View{f.view}, f.err
}
func (f *fakeEgresses) Get(context.Context, string) (egress.View, error) { return f.view, f.err }
func (f *fakeEgresses) Create(_ context.Context, value egress.Egress) (egress.View, error) {
	f.created = value
	return f.view, f.err
}
func (f *fakeEgresses) Update(_ context.Context, _ string, patch egress.Patch) (egress.View, error) {
	f.updated = patch
	return f.view, f.err
}
func (f *fakeEgresses) Delete(context.Context, string) error { return f.err }
func (f *fakeEgresses) Test(context.Context, string) (egress.TestResult, error) {
	return egress.TestResult{HTTP: egress.ProbeResult{OK: true}, SOCKS5: egress.ProbeResult{OK: true}}, f.err
}
func (f *fakeEgresses) Endpoint(_ context.Context, _ string, reveal bool) (egress.Endpoint, error) {
	f.revealed = reveal
	return egress.Endpoint{HTTPURL: "http://user:********@proxy.example.com:17890", SOCKS5URL: "socks5h://user:********@proxy.example.com:17890"}, f.err
}

type fakeSettings struct {
	value settings.Settings
	err   error
}

func (f *fakeSettings) Get(context.Context) (settings.Settings, error) { return f.value, f.err }
func (f *fakeSettings) Put(_ context.Context, value settings.Settings) error {
	f.value = value
	return f.err
}

func newTestHandler() (http.Handler, *fakeSubscriptions, *fakeNodes, *fakeEgresses, *fakeSettings) {
	subs := &fakeSubscriptions{view: subscription.View{ID: "sub", Name: "main", HasURL: true, URLHost: "example.com"}}
	nodes := &fakeNodes{views: []node.View{{Name: "node-a", EgressIDs: []string{}}}, results: map[string]node.DelayResult{"node-a": {Timeout: false}}}
	egresses := &fakeEgresses{view: egress.View{ID: "egr", Name: "office", Username: "user", HasPassword: true}}
	configured := &fakeSettings{value: settings.Settings{AdvertiseHost: "proxy.example.com", TestURL: "http://test.local/204"}}
	handler := NewServer(Deps{AdminKey: "management-secret", Kernel: testkit.NewFakeEngine(), Subscriptions: subs, Nodes: nodes, Egresses: egresses, Settings: configured})
	return handler, subs, nodes, egresses, configured
}

func request(t *testing.T, handler http.Handler, method, path, body string, authenticated bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if authenticated {
		req.Header.Set("Authorization", "bEaReR management-secret")
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	return response
}

func TestEnvJSDoesNotExposeAdminKey(t *testing.T) {
	handler, _, _, _, _ := newTestHandler()
	response := request(t, handler, http.MethodGet, "/env.js", "", false)
	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "management-secret") {
		t.Fatalf("env.js = %d %s", response.Code, response.Body.String())
	}
}

func TestAuthenticationHealthAndRouteErrors(t *testing.T) {
	handler, _, _, _, _ := newTestHandler()
	if response := request(t, handler, http.MethodGet, "/healthz", "", false); response.Code != http.StatusOK {
		t.Fatalf("health = %d %s", response.Code, response.Body.String())
	}
	response := request(t, handler, http.MethodGet, "/admin/kernel/status", "", false)
	if response.Code != http.StatusUnauthorized || strings.Contains(response.Body.String(), "management-secret") {
		t.Fatalf("unauthenticated = %d %s", response.Code, response.Body.String())
	}
	if response := request(t, handler, http.MethodGet, "/admin/kernel/status", "", true); response.Code != http.StatusOK {
		t.Fatalf("authenticated status = %d %s", response.Code, response.Body.String())
	}
	if response := request(t, handler, http.MethodGet, "/admin/missing", "", true); response.Code != http.StatusNotFound {
		t.Fatalf("unknown route = %d", response.Code)
	}
	wrongKey := httptest.NewRequest(http.MethodGet, "/admin/kernel/status", nil)
	wrongKey.Header.Set("Authorization", "Bearer definitely-wrong")
	wrongKeyResponse := httptest.NewRecorder()
	handler.ServeHTTP(wrongKeyResponse, wrongKey)
	if wrongKeyResponse.Code != http.StatusUnauthorized {
		t.Fatalf("wrong key = %d", wrongKeyResponse.Code)
	}

	disabledKernel := testkit.NewFakeEngine()
	disabledKernel.StatusValue.State = "disabled"
	disabledHealth := NewServer(Deps{AdminKey: "management-secret", Kernel: disabledKernel})
	if response := request(t, disabledHealth, http.MethodGet, "/healthz", "", false); response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), `"state":"disabled"`) {
		t.Fatalf("disabled health = %d %s", response.Code, response.Body.String())
	}
}

func TestSubscriptionAndNodeRoutes(t *testing.T) {
	handler, subs, nodes, _, _ := newTestHandler()
	for _, test := range []struct {
		method, path, body string
		status             int
	}{
		{http.MethodGet, "/admin/subscriptions", "", 200},
		{http.MethodGet, "/admin/subscriptions/sub", "", 200},
		{http.MethodPost, "/admin/subscriptions", `{"name":"main","url":"https://example.com/private?token=secret","auto_update":true,"interval_minutes":60}`, 201},
		{http.MethodPut, "/admin/subscriptions/sub", `{"name":"renamed","auto_update":false,"interval_minutes":30}`, 200},
		{http.MethodDelete, "/admin/subscriptions/sub", "", 204},
		{http.MethodPost, "/admin/subscriptions/sub/refresh", "", 200},
		{http.MethodGet, "/admin/subscriptions/sub/nodes?q=alp&type=ss", "", 200},
		{http.MethodPost, "/admin/subscriptions/sub/delay", `{"names":["node-a"]}`, 200},
	} {
		response := request(t, handler, test.method, test.path, test.body, true)
		if response.Code != test.status {
			t.Errorf("%s %s = %d %s", test.method, test.path, response.Code, response.Body.String())
		}
		if strings.Contains(response.Body.String(), "token=secret") {
			t.Fatalf("full subscription URL leaked: %s", response.Body.String())
		}
	}
	if subs.created.URL != "https://example.com/private?token=secret" || subs.updated.URL != nil {
		t.Fatalf("subscription request mapping = %+v %+v", subs.created, subs.updated)
	}
	if nodes.query != "alp" || nodes.kind != "ss" || len(nodes.names) != 1 || nodes.names[0] != "node-a" {
		t.Fatalf("node request mapping = %+v", nodes)
	}
}

func TestEgressAndSettingsRoutes(t *testing.T) {
	handler, _, _, egresses, configured := newTestHandler()
	password := "egress-secret"
	body := `{"name":"office","subscription_id":"sub","node_name":"node-a","username":"user-name","password":"egress-secret","enabled":true}`
	for _, test := range []struct {
		method, path, body string
		status             int
	}{
		{http.MethodGet, "/admin/egresses", "", 200},
		{http.MethodGet, "/admin/egresses/egr", "", 200},
		{http.MethodPost, "/admin/egresses", body, 201},
		{http.MethodPut, "/admin/egresses/egr", body, 200},
		{http.MethodPost, "/admin/egresses/egr/test", "", 200},
		{http.MethodGet, "/admin/egresses/egr/endpoint?reveal=true", "", 200},
		{http.MethodDelete, "/admin/egresses/egr", "", 204},
		{http.MethodGet, "/admin/settings", "", 200},
		{http.MethodPut, "/admin/settings", `{"advertise_host":"new.example.com","test_url":"https://new.example.com/204"}`, 200},
	} {
		response := request(t, handler, test.method, test.path, test.body, true)
		if response.Code != test.status {
			t.Errorf("%s %s = %d %s", test.method, test.path, response.Code, response.Body.String())
		}
		if strings.Contains(response.Body.String(), password) {
			t.Fatalf("egress password leaked: %s", response.Body.String())
		}
	}
	if egresses.created.Password != password || egresses.updated.Password == nil || *egresses.updated.Password != password || !egresses.revealed {
		t.Fatalf("egress request mapping = %+v %+v reveal=%v", egresses.created, egresses.updated, egresses.revealed)
	}
	if configured.value.AdvertiseHost != "new.example.com" || configured.value.TestURL != "https://new.example.com/204" {
		t.Fatalf("settings were not updated: %+v", configured.value)
	}
}

func TestStrictJSONAndDomainErrors(t *testing.T) {
	handler, subs, _, _, _ := newTestHandler()
	oversized := `{"name":"` + strings.Repeat("x", 1<<20) + `"}`
	for _, body := range []string{`{"name":"x","unknown":true}`, `{"name":`, `{} {}`, oversized} {
		response := request(t, handler, http.MethodPost, "/admin/subscriptions", body, true)
		if response.Code != http.StatusBadRequest {
			t.Errorf("invalid JSON body returned %d: %s", response.Code, response.Body.String())
		}
		var envelope errorEnvelope
		if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil || envelope.Error.Code != apperr.InvalidJSON {
			t.Errorf("invalid JSON envelope = %+v, %v", envelope, err)
		}
	}
	subs.err = apperr.WithRefs(apperr.New(apperr.InUse, "subscription is in use"), []string{"office"})
	response := request(t, handler, http.MethodDelete, "/admin/subscriptions/sub", "", true)
	if response.Code != http.StatusConflict || !bytes.Contains(response.Body.Bytes(), []byte(`"refs":["office"]`)) {
		t.Fatalf("in_use response = %d %s", response.Code, response.Body.String())
	}
	subs.err = errors.New("sensitive internal details")
	response = request(t, handler, http.MethodGet, "/admin/subscriptions", "", true)
	if response.Code != http.StatusInternalServerError || strings.Contains(response.Body.String(), "sensitive") {
		t.Fatalf("internal error response = %d %s", response.Code, response.Body.String())
	}
}

func TestErrorStatusMapping(t *testing.T) {
	for code, expected := range map[apperr.Code]int{
		apperr.Unauthorized: 401, apperr.NotFound: 404, apperr.AlreadyExists: 409, apperr.InUse: 409,
		apperr.InvalidJSON: 400, apperr.InvalidRequest: 400, apperr.InvalidConfig: 400,
		apperr.SubscriptionFetchFailed: 502, apperr.KernelUnavailable: 503, apperr.StorageError: 500,
		apperr.Code("future_code"): 500,
	} {
		if got := statusOf(code); got != expected {
			t.Errorf("statusOf(%q) = %d, want %d", code, got, expected)
		}
	}
}

func TestLogsValidationAndCursor(t *testing.T) {
	handler, _, _, _, _ := newTestHandler()
	ringlog.Clear()
	ringlog.Push(ringlog.LevelInfo, "test", "first")
	ringlog.Push(ringlog.LevelWarn, "test", "second")
	response := request(t, handler, http.MethodGet, "/admin/logs?since=0&limit=1", "", true)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "first") {
		t.Fatalf("logs = %d %s", response.Code, response.Body.String())
	}
	for _, path := range []string{"/admin/logs?after=bad&since=0", "/admin/logs?limit=0", "/admin/logs?level=debug"} {
		if response := request(t, handler, http.MethodGet, path, "", true); response.Code != http.StatusBadRequest {
			t.Errorf("%s = %d", path, response.Code)
		}
	}
}

func (f *fakeEgresses) ReassignPorts(context.Context) (int, error) { return 1, f.err }

func (f *fakeEgresses) CheckTarget(context.Context, string, string, int64) (probe.FetchResult, error) {
	return probe.FetchResult{OK: true, StatusCode: 200, LatencyMS: 42, Bytes: 1024, DurationMS: 50, SpeedBPS: 20480}, f.err
}

func (f *fakeEgresses) CheckGeo(context.Context, string) (egress.GeoInfo, error) {
	return egress.GeoInfo{OK: true, IP: "203.0.113.9", Country: "United States", CountryCode: "US", Location: "Los Angeles, California"}, f.err
}

func TestCheckEgressKinds(t *testing.T) {
	server := NewServer(Deps{AdminKey: "secret", Egresses: &fakeEgresses{}})
	for _, tc := range []struct {
		body     string
		wantKey  string
		wantCode int
	}{
		{`{"kind":"site","url":"https://example.com"}`, "latency_ms", http.StatusOK},
		{`{"kind":"speed","url":"https://example.com/big"}`, "speed_bps", http.StatusOK},
		{`{"kind":"geo"}`, "country", http.StatusOK},
		{`{"kind":"bogus"}`, "error", http.StatusBadRequest},
	} {
		req := httptest.NewRequest(http.MethodPost, "/admin/egresses/egr_1/check", strings.NewReader(tc.body))
		req.Header.Set("Authorization", "Bearer secret")
		recorder := httptest.NewRecorder()
		server.ServeHTTP(recorder, req)
		if recorder.Code != tc.wantCode {
			t.Fatalf("%s status %d: %s", tc.body, recorder.Code, recorder.Body)
		}
		if !strings.Contains(recorder.Body.String(), tc.wantKey) {
			t.Fatalf("%s missing %q: %s", tc.body, tc.wantKey, recorder.Body)
		}
	}
}
