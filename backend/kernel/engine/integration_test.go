package engine_test

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/internal/testkit"
	"github.com/aceaura/model-surge-proxy/backend/kernel/engine"
	"golang.org/x/net/proxy"
	"gopkg.in/yaml.v3"
)

const (
	testSubscription = "sub-a"
	testEgress       = "egr-a"
	testUsername     = "listener-user"
	testPassword     = "listener-password"
)

type nodeFixture struct {
	name string
	addr string
}

type kernelFixture struct {
	engine       engine.Engine
	desired      engine.Desired
	providerPath string
	listenAddr   string
}

func TestMihomoMixedForwardingAuthenticationNodesAndDelay(t *testing.T) {
	upstream := testkit.NewUpstream(t, testkit.UpstreamOptions{Body: "through-kernel"})
	node := testkit.NewSOCKS5Proxy(t, testkit.SOCKS5ProxyOptions{})
	fixture := newKernelFixture(t, nodeFixture{name: "node-a", addr: node.Addr()})

	wrongConn, _, response := httpConnect(t, fixture.listenAddr, upstream.Addr(), testUsername, "wrong-password")
	if response.StatusCode != http.StatusProxyAuthRequired || response.Header.Get("Proxy-Authenticate") == "" {
		t.Fatalf("wrong HTTP credentials response = %s, headers=%v", response.Status, response.Header)
	}
	response.Body.Close()
	wrongConn.Close()
	wrongSOCKS, err := proxy.SOCKS5("tcp", fixture.listenAddr, &proxy.Auth{User: testUsername, Password: "wrong-password"}, proxy.Direct)
	if err != nil {
		t.Fatal(err)
	}
	if conn, err := wrongSOCKS.Dial("tcp", upstream.Addr()); err == nil {
		conn.Close()
		t.Fatal("SOCKS5 wrong-password dial succeeded")
	}
	if node.Count() != 0 || upstream.Count() != 0 {
		t.Fatalf("authentication failures reached node/upstream: node=%d upstream=%d", node.Count(), upstream.Count())
	}

	conn, reader, response := httpConnect(t, fixture.listenAddr, upstream.Addr(), testUsername, testPassword)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("HTTP CONNECT response = %s", response.Status)
	}
	writeTunnelGET(t, conn, reader, upstream.Addr(), "/http-connect", "through-kernel")
	conn.Close()

	socks, err := proxy.SOCKS5("tcp", fixture.listenAddr, &proxy.Auth{User: testUsername, Password: testPassword}, proxy.Direct)
	if err != nil {
		t.Fatal(err)
	}
	socksConn, err := socks.Dial("tcp", upstream.Addr())
	if err != nil {
		t.Fatalf("authenticated SOCKS5 dial: %v", err)
	}
	writeTunnelGET(t, socksConn, bufio.NewReader(socksConn), upstream.Addr(), "/socks5", "through-kernel")
	socksConn.Close()
	if node.TargetCount(upstream.Addr()) != 2 || upstream.Count() != 2 {
		t.Fatalf("forwarding counts: node=%d targets=%v upstream=%d", node.TargetCount(upstream.Addr()), node.Targets(), upstream.Count())
	}

	nodes, err := fixture.engine.Nodes(testSubscription)
	if err != nil || len(nodes) != 1 || nodes[0].Name != "node-a" || nodes[0].Type != "Socks5" {
		t.Fatalf("Nodes = %#v, %v", nodes, err)
	}
	delay, err := fixture.engine.Delay(context.Background(), testSubscription, "node-a", upstream.URL()+"/delay", 5*time.Second)
	if err != nil || delay < 0 {
		t.Fatalf("Delay = %d, %v", delay, err)
	}
	if _, err := fixture.engine.Nodes("sub-missing"); !errors.Is(err, engine.ErrNotFound) {
		t.Fatalf("missing subscription error = %v", err)
	}
	if _, err := fixture.engine.Delay(context.Background(), testSubscription, "node-a", "file:///etc/passwd", time.Second); !errors.Is(err, engine.ErrInvalidConfig) {
		t.Fatalf("invalid delay URL error = %v", err)
	}
	if status := fixture.engine.Status(); status.State != engine.StateReady || status.EgressCount != 1 || status.ListeningCount != 1 {
		t.Fatalf("ready status = %#v", status)
	}
}

func TestMihomoSelectionOnlyApplyPreservesEstablishedConnection(t *testing.T) {
	upstream := testkit.NewUpstream(t, testkit.UpstreamOptions{Body: "selected"})
	nodeA := testkit.NewSOCKS5Proxy(t, testkit.SOCKS5ProxyOptions{})
	nodeB := testkit.NewSOCKS5Proxy(t, testkit.SOCKS5ProxyOptions{})
	fixture := newKernelFixture(t,
		nodeFixture{name: "node-a", addr: nodeA.Addr()},
		nodeFixture{name: "node-b", addr: nodeB.Addr()},
	)

	established, reader, response := httpConnect(t, fixture.listenAddr, upstream.Addr(), testUsername, testPassword)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("initial CONNECT = %s", response.Status)
	}
	defer established.Close()
	writeTunnelGET(t, established, reader, upstream.Addr(), "/before", "selected")

	changed := fixture.desired
	changed.Egresses = append([]engine.Egress(nil), fixture.desired.Egresses...)
	changed.Egresses[0].NodeName = "node-b"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := fixture.engine.Apply(ctx, changed); err != nil {
		t.Fatalf("selection-only Apply: %v", err)
	}
	writeTunnelGET(t, established, reader, upstream.Addr(), "/after", "selected")
	if nodeA.Count() != 1 || nodeB.Count() != 0 {
		t.Fatalf("selection recreated established route: A=%d B=%d", nodeA.Count(), nodeB.Count())
	}

	newConn, newReader, response := httpConnect(t, fixture.listenAddr, upstream.Addr(), testUsername, testPassword)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("new CONNECT = %s", response.Status)
	}
	writeTunnelGET(t, newConn, newReader, upstream.Addr(), "/new-node", "selected")
	newConn.Close()
	if nodeA.Count() != 1 || nodeB.Count() != 1 || upstream.Count() != 3 {
		t.Fatalf("new connection did not use node-b: A=%d B=%d upstream=%d", nodeA.Count(), nodeB.Count(), upstream.Count())
	}
}

func TestMihomoNodeDisappearanceRejectsAndRestorationRecovers(t *testing.T) {
	upstream := testkit.NewUpstream(t, testkit.UpstreamOptions{Body: "provider"})
	nodeA := testkit.NewSOCKS5Proxy(t, testkit.SOCKS5ProxyOptions{})
	nodeB := testkit.NewSOCKS5Proxy(t, testkit.SOCKS5ProxyOptions{})
	fixture := newKernelFixture(t, nodeFixture{name: "node-a", addr: nodeA.Addr()})
	client := kernelHTTPClient(fixture.listenAddr)
	response, err := client.Get(upstream.URL() + "/before-removal")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("initial response = %s", response.Status)
	}

	writeProviderNodes(t, fixture.providerPath, nodeFixture{name: "node-b", addr: nodeB.Addr()})
	if err := fixture.engine.ReloadProvider(context.Background(), testSubscription); err != nil {
		t.Fatalf("reload without selected node: %v", err)
	}
	waitFor(t, 5*time.Second, func() bool {
		return fixture.engine.Select(testEgress, "node-a") != nil
	}, "selected node to disappear from select group")
	beforeUpstream, beforeB := upstream.Count(), nodeB.Count()
	response, err = client.Get(upstream.URL() + "/must-reject")
	if err == nil {
		response.Body.Close()
		if response.StatusCode != http.StatusBadGateway {
			t.Fatalf("removed node response = %s, want 502", response.Status)
		}
	}
	if upstream.Count() != beforeUpstream || nodeB.Count() != beforeB {
		t.Fatalf("removed node leaked directly or fell back: upstream %d->%d node-b %d->%d", beforeUpstream, upstream.Count(), beforeB, nodeB.Count())
	}

	writeProviderNodes(t, fixture.providerPath,
		nodeFixture{name: "node-a", addr: nodeA.Addr()},
		nodeFixture{name: "node-b", addr: nodeB.Addr()},
	)
	if err := fixture.engine.ReloadProvider(context.Background(), testSubscription); err != nil {
		t.Fatalf("restore provider: %v", err)
	}
	waitFor(t, 5*time.Second, func() bool {
		return fixture.engine.Select(testEgress, "node-a") == nil
	}, "restored node to become selectable")
	response, err = client.Get(upstream.URL() + "/recovered")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || nodeA.Count() != 2 || nodeB.Count() != 0 {
		t.Fatalf("recovery response/counts = %v A=%d B=%d", response.Status, nodeA.Count(), nodeB.Count())
	}
}

func TestMihomoSSEIsNotBuffered(t *testing.T) {
	const interval = 500 * time.Millisecond
	upstream := testkit.NewUpstream(t, testkit.UpstreamOptions{
		SSEData: []string{"first", "second"}, SSEInterval: interval,
	})
	node := testkit.NewSOCKS5Proxy(t, testkit.SOCKS5ProxyOptions{})
	fixture := newKernelFixture(t, nodeFixture{name: "node-a", addr: node.Addr()})
	client := kernelHTTPClient(fixture.listenAddr)
	started := time.Now()
	response, err := client.Get(upstream.URL() + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	first := readSSEEvent(t, reader)
	firstAt := time.Since(started)
	if first != "data: first\n\n" {
		t.Fatalf("first event = %q", first)
	}
	second := readSSEEvent(t, reader)
	secondAt := time.Since(started)
	if second != "data: second\n\n" {
		t.Fatalf("second event = %q", second)
	}
	if firstAt >= 400*time.Millisecond {
		t.Fatalf("first event appears buffered until later chunk: %v", firstAt)
	}
	if secondAt-firstAt < 350*time.Millisecond {
		t.Fatalf("SSE chunks arrived together; first=%v second=%v", firstAt, secondAt)
	}
}

func TestMihomoInvalidCandidatePreservesListenerAndEmptyApplyDisables(t *testing.T) {
	upstream := testkit.NewUpstream(t, testkit.UpstreamOptions{Body: "stable"})
	node := testkit.NewSOCKS5Proxy(t, testkit.SOCKS5ProxyOptions{})
	fixture := newKernelFixture(t, nodeFixture{name: "node-a", addr: node.Addr()})
	if err := os.WriteFile(fixture.providerPath, []byte("proxies: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fixture.engine.Apply(context.Background(), fixture.desired); !errors.Is(err, engine.ErrInvalidConfig) {
		t.Fatalf("invalid candidate error = %v", err)
	}
	client := kernelHTTPClient(fixture.listenAddr)
	response, err := client.Get(upstream.URL() + "/still-running")
	if err != nil {
		t.Fatalf("last good listener was replaced: %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("last good response = %s", response.Status)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := fixture.engine.Apply(ctx, engine.Desired{}); err != nil {
		t.Fatalf("empty Apply: %v", err)
	}
	if status := fixture.engine.Status(); status.State != engine.StateDisabled || status.ListeningCount != 0 || status.EgressCount != 0 || status.StartedAt != nil {
		t.Fatalf("disabled status = %#v", status)
	}
	conn, err := net.DialTimeout("tcp", fixture.listenAddr, 300*time.Millisecond)
	if err == nil {
		conn.Close()
		t.Fatal("listener remained reachable after empty Apply")
	}
}

func newKernelFixture(t *testing.T, nodes ...nodeFixture) kernelFixture {
	t.Helper()
	dataDir := t.TempDir()
	providerPath := filepath.Join(dataDir, testSubscription+".yaml")
	writeProviderNodes(t, providerPath, nodes...)
	port := reservePort(t)
	desired := engine.Desired{
		Bind: "127.0.0.1", ProviderDir: dataDir,
		Subscriptions: []engine.Subscription{{ID: testSubscription}},
		Egresses: []engine.Egress{{
			ID: testEgress, SubscriptionID: testSubscription, NodeName: nodes[0].name,
			Enabled: true, ListenPort: port, Username: testUsername, Password: testPassword,
		}},
	}
	kernel, err := engine.NewMihomo(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	fixture := kernelFixture{engine: kernel, desired: desired, providerPath: providerPath, listenAddr: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}
	t.Cleanup(func() {
		if err := kernel.Close(); err != nil {
			t.Errorf("close kernel: %v", err)
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := kernel.Apply(ctx, desired); err != nil {
		t.Fatalf("apply kernel fixture: %v", err)
	}
	return fixture
}

func writeProviderNodes(t *testing.T, path string, nodes ...nodeFixture) {
	t.Helper()
	proxies := make([]map[string]any, 0, len(nodes))
	for _, node := range nodes {
		host, portText, err := net.SplitHostPort(node.addr)
		if err != nil {
			t.Fatal(err)
		}
		port, err := strconv.Atoi(portText)
		if err != nil {
			t.Fatal(err)
		}
		proxies = append(proxies, map[string]any{
			"name": node.name, "type": "socks5", "server": host, "port": port,
		})
	}
	data, err := yaml.Marshal(map[string]any{"proxies": proxies})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func reservePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func httpConnect(t *testing.T, listenAddr, target, username, password string) (net.Conn, *bufio.Reader, *http.Response) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", listenAddr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial mixed listener: %v", err)
	}
	if err := conn.SetDeadline(time.Now().Add(8 * time.Second)); err != nil {
		t.Fatal(err)
	}
	credential := base64.StdEncoding.EncodeToString([]byte(username + ":" + password))
	if _, err := fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\nProxy-Authorization: Basic %s\r\n\r\n", target, target, credential); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, &http.Request{Method: http.MethodConnect})
	if err != nil {
		conn.Close()
		t.Fatalf("read CONNECT response: %v", err)
	}
	return conn, reader, response
}

func writeTunnelGET(t *testing.T, conn net.Conn, reader *bufio.Reader, host, path, wantBody string) {
	t.Helper()
	if _, err := fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: %s\r\n\r\n", path, host); err != nil {
		t.Fatal(err)
	}
	response, err := http.ReadResponse(reader, &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatalf("read tunneled response: %v", err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || string(body) != wantBody {
		t.Fatalf("tunneled response = %s %q", response.Status, body)
	}
}

func kernelHTTPClient(listenAddr string) *http.Client {
	proxyURL := &url.URL{Scheme: "http", Host: listenAddr, User: url.UserPassword(testUsername, testPassword)}
	return &http.Client{
		Timeout: 8 * time.Second,
		Transport: &http.Transport{
			Proxy: http.ProxyURL(proxyURL), DisableKeepAlives: true,
		},
	}
}

func readSSEEvent(t *testing.T, reader *bufio.Reader) string {
	t.Helper()
	var event strings.Builder
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read SSE event: %v (partial %q)", err, event.String())
		}
		event.WriteString(line)
		if line == "\n" || line == "\r\n" {
			return event.String()
		}
	}
}

func waitFor(t *testing.T, timeout time.Duration, condition func() bool, description string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !condition() {
		t.Fatalf("timed out waiting for %s", description)
	}
}
