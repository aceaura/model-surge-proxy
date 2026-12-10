package testkit

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/probe"
)

func TestHTTPProxyForwardConnectAndAuthentication(t *testing.T) {
	upstream := NewUpstream(t, UpstreamOptions{Body: `{"ok":true}`})
	proxyServer := NewHTTPProxy(t, HTTPProxyOptions{Username: "alice", Password: "secret"})
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyURL(proxyServer.ProxyURL())
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	response, err := client.Get(upstream.URL() + "/forward?q=1")
	if err != nil {
		t.Fatalf("forward through proxy: %v", err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || string(body) != `{"ok":true}` {
		t.Fatalf("unexpected forwarded response: %d %q", response.StatusCode, body)
	}
	if proxyServer.ForwardCount() != 1 || upstream.Count() != 1 {
		t.Fatalf("forward was not recorded: proxy=%d upstream=%d", proxyServer.ForwardCount(), upstream.Count())
	}
	request := upstream.Requests()[0]
	if request.Header.Get("Proxy-Authorization") != "" {
		t.Fatal("proxy credential leaked to upstream")
	}

	tlsUpstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "tunnelled")
	}))
	defer tlsUpstream.Close()
	roots := x509.NewCertPool()
	roots.AddCert(tlsUpstream.Certificate())
	transport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	response, err = client.Get(tlsUpstream.URL)
	if err != nil {
		t.Fatalf("CONNECT through proxy: %v", err)
	}
	body, _ = io.ReadAll(response.Body)
	response.Body.Close()
	if string(body) != "tunnelled" || proxyServer.ConnectCount() != 1 {
		t.Fatalf("CONNECT failed: body=%q connections=%d", body, proxyServer.ConnectCount())
	}

	badURL := proxyServer.ProxyURL()
	badURL.User = url.UserPassword("alice", "wrong")
	transport.Proxy = http.ProxyURL(badURL)
	response, err = client.Get(upstream.URL())
	if err != nil {
		t.Fatalf("request with bad proxy credentials: %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusProxyAuthRequired {
		t.Fatalf("bad proxy credentials returned %d", response.StatusCode)
	}
}

func TestSubscriptionServerAndDelayedSSE(t *testing.T) {
	subscription := NewSubscriptionServer(t, "first")
	request, _ := http.NewRequest(http.MethodGet, subscription.URL(), nil)
	request.Header.Set("User-Agent", "msp-test")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if string(body) != "first" {
		t.Fatalf("initial body = %q", body)
	}
	subscription.Set(http.StatusServiceUnavailable, "second")
	response, err = http.Get(subscription.URL())
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusServiceUnavailable || string(body) != "second" {
		t.Fatalf("mutated response = %d %q", response.StatusCode, body)
	}
	requests := subscription.Requests()
	if len(requests) != 2 || requests[0].Header.Get("User-Agent") != "msp-test" {
		t.Fatalf("subscription requests not recorded: %#v", requests)
	}

	upstream := NewUpstream(t, UpstreamOptions{SSEData: []string{"one", "two", "three"}, SSEInterval: 40 * time.Millisecond})
	response, err = http.Get(upstream.URL())
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(response.Body)
	response.Body.Close()
	if got := string(body); got != "data: one\n\ndata: two\n\ndata: three\n\n" {
		t.Fatalf("SSE body = %q", got)
	}
	sent := upstream.SSESentAt()
	if len(sent) != 3 {
		t.Fatalf("SSE send timestamps = %d", len(sent))
	}
	for index := 1; index < len(sent); index++ {
		if delta := sent[index].Sub(sent[index-1]); delta < 30*time.Millisecond || delta > 2*time.Second {
			t.Fatalf("SSE interval %d = %v", index, delta)
		}
	}
}

func TestProbeSOCKS5H(t *testing.T) {
	upstream := NewUpstream(t, UpstreamOptions{Body: "ok"})
	proxyServer := NewSOCKS5Proxy(t, SOCKS5ProxyOptions{Username: "bob", Password: "secret"})
	result := probe.SOCKS5H(context.Background(), proxyServer.Addr(), "bob", "secret", upstream.URL())
	if !result.OK {
		t.Fatalf("SOCKS5H probe failed: %+v", result)
	}
	if proxyServer.Count() != 1 || upstream.Count() != 1 {
		t.Fatalf("SOCKS5H request not recorded: proxy=%d upstream=%d", proxyServer.Count(), upstream.Count())
	}
	bad := probe.SOCKS5H(context.Background(), proxyServer.Addr(), "bob", "wrong-secret", upstream.URL())
	if bad.OK || bad.Error == "" || strings.Contains(bad.Error, "wrong-secret") {
		t.Fatalf("bad SOCKS5H probe result: %+v", bad)
	}
}
