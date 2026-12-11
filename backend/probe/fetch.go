package probe

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/redact"
)

// FetchResult describes a bounded GET through an egress: response status,
// header latency, drained bytes and the resulting average download speed.
type FetchResult struct {
	OK         bool   `json:"ok"`
	StatusCode int    `json:"status_code,omitempty"`
	LatencyMS  int    `json:"latency_ms"`
	Bytes      int64  `json:"bytes"`
	DurationMS int    `json:"duration_ms"`
	SpeedBPS   int64  `json:"speed_bps"`
	Error      string `json:"error,omitempty"`
}

// Fetch issues a GET through the HTTP listener of an egress and drains at
// most maxBytes of the body. Latency is measured to the response headers,
// duration to the fully drained (or truncated) body.
func Fetch(ctx context.Context, address, username, password, target string, maxBytes int64) FetchResult {
	return fetch(ctx, address, username, password, target, maxBytes, io.Discard)
}

// FetchBody is Fetch with the (bounded) response body captured for decoding.
func FetchBody(ctx context.Context, address, username, password, target string, maxBytes int64) ([]byte, FetchResult) {
	var body bytes.Buffer
	result := fetch(ctx, address, username, password, target, maxBytes, &body)
	return body.Bytes(), result
}

func fetch(ctx context.Context, address, username, password, target string, maxBytes int64, sink io.Writer) FetchResult {
	started := time.Now()
	proxyURL := &url.URL{Scheme: "http", Host: address, User: url.UserPassword(username, password)}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyURL(proxyURL)
	transport.DialContext = (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport.TLSHandshakeTimeout = 8 * time.Second
	transport.ResponseHeaderTimeout = 15 * time.Second
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return FetchResult{Error: "invalid target URL"}
	}
	resp, err := client.Do(req)
	if err != nil {
		return FetchResult{Error: redact.Error(err, password, username)}
	}
	latency := max(1, int(time.Since(started)/time.Millisecond))
	written, copyErr := io.Copy(sink, io.LimitReader(resp.Body, maxBytes))
	closeErr := resp.Body.Close()
	duration := max(1, int(time.Since(started)/time.Millisecond))
	result := FetchResult{StatusCode: resp.StatusCode, LatencyMS: latency, Bytes: written, DurationMS: duration}
	result.SpeedBPS = written * 1000 / int64(duration)
	if copyErr != nil {
		result.Error = redact.Error(copyErr, password, username)
		return result
	}
	if closeErr != nil {
		result.Error = redact.Error(closeErr, password, username)
		return result
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		result.Error = http.StatusText(resp.StatusCode)
		return result
	}
	result.OK = true
	return result
}
