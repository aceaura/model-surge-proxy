package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestAdminRoutesRemainAuthenticatedJSON(t *testing.T) {
	handler, _, _, _, _ := newTestHandler()
	response := request(t, handler, http.MethodGet, "/admin/missing", "", true)
	if response.Code != http.StatusNotFound {
		t.Fatalf("authenticated unknown admin route = %d %s", response.Code, response.Body.String())
	}
	assertJSONResponse(t, response)
	var envelope errorEnvelope
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("unknown admin route returned invalid JSON: %v", err)
	}

	response = request(t, handler, http.MethodGet, "/admin/missing", "", false)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated unknown admin route = %d %s", response.Code, response.Body.String())
	}
	assertJSONResponse(t, response)
}

func TestRootServesAdminWebIndex(t *testing.T) {
	handler, _, _, _, _ := newTestHandler()
	response := request(t, handler, http.MethodGet, "/", "", false)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "管理端静态资源") {
		t.Fatalf("admin web root = %d %s", response.Code, response.Body.String())
	}
	if contentType := response.Header().Get("Content-Type"); !strings.Contains(contentType, "text/html") {
		t.Fatalf("admin web content type = %q", contentType)
	}
}

func assertJSONResponse(t *testing.T, response interface {
	Header() http.Header
}) {
	t.Helper()
	contentType := response.Header().Get("Content-Type")
	if !strings.Contains(contentType, "application/json") || strings.Contains(contentType, "text/html") {
		t.Fatalf("response content type = %q, want JSON", contentType)
	}
}
