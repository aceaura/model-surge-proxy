package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/usage"
)

type fakeUsage struct {
	lastFilter      usage.Filter
	lastGranularity string
}

func (f *fakeUsage) Summary(_ context.Context, filter usage.Filter) (usage.Summary, error) {
	f.lastFilter = filter
	return usage.Summary{UploadBytes: 10, DownloadBytes: 20, TotalBytes: 30, Connections: 3, ActiveEgresses: 1}, nil
}

func (f *fakeUsage) Trend(_ context.Context, filter usage.Filter, granularity string) ([]usage.Bucket, error) {
	f.lastFilter = filter
	f.lastGranularity = granularity
	return []usage.Bucket{{Bucket: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), UploadBytes: 1}}, nil
}

func (f *fakeUsage) ByEgress(_ context.Context, filter usage.Filter) ([]usage.Group, error) {
	f.lastFilter = filter
	return []usage.Group{{Key: "egr_a", Name: "A", TotalBytes: 30}}, nil
}

func (f *fakeUsage) BySubscription(_ context.Context, filter usage.Filter) ([]usage.Group, error) {
	f.lastFilter = filter
	return []usage.Group{{Key: "sub_a", Name: "SubA", TotalBytes: 60}}, nil
}

func usageRequest(t *testing.T, fake *fakeUsage, path string) *httptest.ResponseRecorder {
	t.Helper()
	server := NewServer(Deps{AdminKey: "secret", Usage: fake})
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer secret")
	recorder := httptest.NewRecorder()
	server.ServeHTTP(recorder, req)
	return recorder
}

func TestUsageSummaryResponseShape(t *testing.T) {
	fake := &fakeUsage{}
	recorder := usageRequest(t, fake, "/admin/usage/summary?egress=egr_a")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body)
	}
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, key := range []string{"upload_bytes", "download_bytes", "total_bytes", "connections", "active_egresses"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("missing key %q in %v", key, body)
		}
	}
	if fake.lastFilter.Egress != "egr_a" {
		t.Fatalf("egress filter not propagated: %#v", fake.lastFilter)
	}
}

func TestUsageRejectsInvalidParams(t *testing.T) {
	fake := &fakeUsage{}
	if recorder := usageRequest(t, fake, "/admin/usage/summary?start=not-a-time"); recorder.Code != http.StatusBadRequest {
		t.Fatalf("invalid start must 400, got %d", recorder.Code)
	}
	if recorder := usageRequest(t, fake, "/admin/usage/trend?granularity=week"); recorder.Code != http.StatusBadRequest {
		t.Fatalf("invalid granularity must 400, got %d", recorder.Code)
	}
}

func TestUsageTrendGranularityDefault(t *testing.T) {
	fake := &fakeUsage{}
	recorder := usageRequest(t, fake, "/admin/usage/trend")
	if recorder.Code != http.StatusOK || fake.lastGranularity != "day" {
		t.Fatalf("unbounded range must default to day, got %q", fake.lastGranularity)
	}
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
	end := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC).Format(time.RFC3339)
	recorder = usageRequest(t, fake, "/admin/usage/trend?start="+start+"&end="+end)
	if recorder.Code != http.StatusOK || fake.lastGranularity != "hour" {
		t.Fatalf("sub-24h range must default to hour, got %q", fake.lastGranularity)
	}
	if fake.lastFilter.Start.IsZero() || fake.lastFilter.End.IsZero() {
		t.Fatal("start/end must be parsed")
	}
	var body struct {
		Granularity string          `json:"granularity"`
		Buckets     []usage.Bucket  `json:"buckets"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode trend: %v", err)
	}
	if body.Granularity != "hour" || len(body.Buckets) != 1 {
		t.Fatalf("unexpected trend body: %#v", body)
	}
}

func TestUsageSubscriptionsResponseShape(t *testing.T) {
	fake := &fakeUsage{}
	recorder := usageRequest(t, fake, "/admin/usage/subscriptions?subscription=sub_a")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body)
	}
	var body struct {
		Subscriptions []usage.Group `json:"subscriptions"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Subscriptions) != 1 || body.Subscriptions[0].Key != "sub_a" {
		t.Fatalf("unexpected body: %#v", body)
	}
	if fake.lastFilter.Subscription != "sub_a" {
		t.Fatalf("subscription filter not propagated: %#v", fake.lastFilter)
	}
}

func TestUsageEgressesResponseShape(t *testing.T) {
	fake := &fakeUsage{}
	recorder := usageRequest(t, fake, "/admin/usage/egresses")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body)
	}
	var body struct {
		Egresses []usage.Group `json:"egresses"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Egresses) != 1 || body.Egresses[0].Key != "egr_a" {
		t.Fatalf("unexpected body: %#v", body)
	}
}
