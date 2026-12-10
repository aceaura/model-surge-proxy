package probe_test

import (
	"context"
	"strings"
	"testing"

	"github.com/aceaura/model-surge-proxy/backend/internal/testkit"
	"github.com/aceaura/model-surge-proxy/backend/probe"
)

func TestHTTPProbeAuthenticationStatusAndRedaction(t *testing.T) {
	upstream := testkit.NewUpstream(t, testkit.UpstreamOptions{Body: "ok", StatusCodes: []int{200, 503}})
	proxyServer := testkit.NewHTTPProxy(t, testkit.HTTPProxyOptions{Username: "user", Password: "password"})
	result := probe.HTTP(context.Background(), proxyServer.Addr(), "user", "password", upstream.URL())
	if !result.OK || result.LatencyMS < 1 {
		t.Fatalf("successful HTTP probe = %+v", result)
	}
	failed := probe.HTTP(context.Background(), proxyServer.Addr(), "user", "password", upstream.URL())
	if failed.OK || failed.Error != "target returned HTTP 503" {
		t.Fatalf("HTTP status probe = %+v", failed)
	}
	unauthorized := probe.HTTP(context.Background(), proxyServer.Addr(), "user", "wrong-password", upstream.URL())
	if unauthorized.OK || unauthorized.Error == "" || strings.Contains(unauthorized.Error, "wrong-password") {
		t.Fatalf("unauthorized HTTP probe = %+v", unauthorized)
	}
}

func TestProbeInputAndAddress(t *testing.T) {
	result := probe.HTTP(context.Background(), "127.0.0.1:1", "user", "password", "://bad")
	if result.OK || result.Error != "invalid test URL" {
		t.Fatalf("invalid URL result = %+v", result)
	}
	if got := probe.Address("::1", 17890); got != "[::1]:17890" {
		t.Fatalf("IPv6 address = %q", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result = probe.SOCKS5H(ctx, "127.0.0.1:1", "user", "password", "http://example.com")
	if result.OK || result.Error == "" {
		t.Fatalf("canceled probe = %+v", result)
	}
}
