// Package probe verifies an egress through HTTP and socks5h independently.
// Response bodies are bounded and drained only for connection reuse; streaming
// response semantics belong to the kernel and are not changed here.
package probe

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/redact"
)

type Result struct {
	OK        bool
	LatencyMS int
	Error     string
}

func HTTP(ctx context.Context, address, username, password, target string) Result {
	return run(ctx, "http", address, username, password, target)
}

func SOCKS5H(ctx context.Context, address, username, password, target string) Result {
	return run(ctx, "socks5h", address, username, password, target)
}

func run(ctx context.Context, scheme, address, username, password, target string) Result {
	started := time.Now()
	proxyURL := &url.URL{Scheme: scheme, Host: address, User: url.UserPassword(username, password)}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyURL(proxyURL)
	transport.DialContext = (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport.TLSHandshakeTimeout = 5 * time.Second
	transport.ResponseHeaderTimeout = 10 * time.Second
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return Result{Error: "invalid test URL"}
	}
	resp, err := client.Do(req)
	if err != nil {
		return Result{Error: redact.Error(err, password, username)}
	}
	_, copyErr := io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
	closeErr := resp.Body.Close()
	latency := max(1, int(time.Since(started)/time.Millisecond))
	if copyErr != nil {
		return Result{LatencyMS: latency, Error: redact.Error(copyErr, password, username)}
	}
	if closeErr != nil {
		return Result{LatencyMS: latency, Error: redact.Error(closeErr, password, username)}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return Result{LatencyMS: latency, Error: fmt.Sprintf("target returned HTTP %d", resp.StatusCode)}
	}
	return Result{OK: true, LatencyMS: latency}
}

func Address(host string, port int) string {
	return net.JoinHostPort(host, strconv.Itoa(port))
}
