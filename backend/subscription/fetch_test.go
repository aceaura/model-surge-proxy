package subscription

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
)

func TestFetcherResponseLimitsHeadersAndErrors(t *testing.T) {
	var userAgent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userAgent = r.Header.Get("User-Agent")
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write([]byte("payload"))
		case "/large":
			_, _ = w.Write(make([]byte, MaxSubscriptionBytes+1))
		case "/slow":
			time.Sleep(100 * time.Millisecond)
			_, _ = w.Write([]byte("late"))
		default:
			http.Error(w, "no", http.StatusBadGateway)
		}
	}))
	defer server.Close()
	fetcher := NewFetcher()
	body, err := fetcher.Fetch(context.Background(), server.URL+"/ok")
	if err != nil || string(body) != "payload" || userAgent != subscriptionUserAgent {
		t.Fatalf("fetch = %q, %v, UA=%q", body, err, userAgent)
	}
	if _, err := fetcher.Fetch(context.Background(), server.URL+"/large"); apperr.CodeOf(err) != apperr.SubscriptionFetchFailed {
		t.Fatalf("oversized fetch error = %v", err)
	}
	if _, err := fetcher.Fetch(context.Background(), server.URL+"/status"); apperr.CodeOf(err) != apperr.SubscriptionFetchFailed {
		t.Fatalf("status fetch error = %v", err)
	}
	fetcher.client.Timeout = 20 * time.Millisecond
	if _, err := fetcher.Fetch(context.Background(), server.URL+"/slow"); apperr.CodeOf(err) != apperr.SubscriptionFetchFailed {
		t.Fatalf("timeout fetch error = %v", err)
	}
}

func TestFetcherRejectsRedirectSchemesAndIgnoresEnvironmentProxy(t *testing.T) {
	tlsServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer tlsServer.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/loop" {
			http.Redirect(w, r, "/loop", http.StatusFound)
			return
		}
		http.Redirect(w, r, tlsServer.URL, http.StatusFound)
	}))
	defer redirect.Close()
	fetcher := NewFetcher()
	if _, err := fetcher.Fetch(context.Background(), redirect.URL); apperr.CodeOf(err) != apperr.SubscriptionFetchFailed {
		t.Fatalf("cross-protocol redirect error = %v", err)
	}
	if _, err := fetcher.Fetch(context.Background(), redirect.URL+"/loop"); apperr.CodeOf(err) != apperr.SubscriptionFetchFailed {
		t.Fatalf("redirect loop error = %v", err)
	}

	var proxied atomic.Int32
	proxyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied.Add(1)
		http.Error(w, "environment proxy must not be used", http.StatusBadGateway)
	}))
	defer proxyServer.Close()
	t.Setenv("HTTP_PROXY", proxyServer.URL)
	t.Setenv("HTTPS_PROXY", proxyServer.URL)
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, "direct")
	}))
	defer direct.Close()
	body, err := NewFetcher().Fetch(context.Background(), direct.URL)
	if err != nil || string(body) != "direct" || proxied.Load() != 0 {
		t.Fatalf("direct fetch = %q, %v, proxy calls=%d", body, err, proxied.Load())
	}
	if _, err := NewFetcher().Fetch(context.Background(), strings.Repeat("bad", 100)); apperr.CodeOf(err) != apperr.SubscriptionFetchFailed {
		t.Fatalf("invalid request error = %v", err)
	}
}
