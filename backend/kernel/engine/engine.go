package engine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/kernel/adapter/outboundgroup"
	"github.com/aceaura/model-surge-proxy/backend/kernel/common/observable"
	"github.com/aceaura/model-surge-proxy/backend/kernel/common/utils"
	"github.com/aceaura/model-surge-proxy/backend/kernel/config"
	C "github.com/aceaura/model-surge-proxy/backend/kernel/constant"
	"github.com/aceaura/model-surge-proxy/backend/kernel/hub/executor"
	"github.com/aceaura/model-surge-proxy/backend/kernel/listener"
	kernellog "github.com/aceaura/model-surge-proxy/backend/kernel/log"
	"github.com/aceaura/model-surge-proxy/backend/kernel/tunnel"
	"github.com/aceaura/model-surge-proxy/backend/redact"
	"github.com/aceaura/model-surge-proxy/backend/ringlog"
	"gopkg.in/yaml.v3"
)

const listenerProbeTimeout = 3 * time.Second

var processSingleton struct {
	sync.Mutex
	active *mihomoEngine
}

type mihomoEngine struct {
	dataDir string
	opMu    sync.Mutex
	stateMu sync.RWMutex
	status  Status
	last    Desired
	hasLast bool
	missing map[string]bool
	secrets map[string]int

	ctx         context.Context
	cancel      context.CancelFunc
	logSub      observable.Subscription[kernellog.Event]
	logDone     chan struct{}
	retryActive bool
	closed      bool
}

// NewMihomo constructs the sole in-process kernel instance. Mihomo retains
// package-global tunnel and listener state, so a second live instance is
// rejected rather than allowing two owners to corrupt that state.
func NewMihomo(dataDir string) (Engine, error) {
	if dataDir == "" {
		return nil, invalid("kernel data directory is required")
	}
	absolute, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("resolve kernel data directory: %w", err)
	}
	if err := os.MkdirAll(absolute, 0o700); err != nil {
		return nil, fmt.Errorf("create kernel data directory: %w", err)
	}
	processSingleton.Lock()
	defer processSingleton.Unlock()
	if processSingleton.active != nil {
		return nil, errors.New("mihomo engine is already running in this process")
	}
	C.SetHomeDir(absolute)
	kernellog.SetRedactor(func(text string) string { return redact.Text(text) })
	ctx, cancel := context.WithCancel(context.Background())
	engine := &mihomoEngine{
		dataDir: absolute,
		status:  Status{State: StateDisabled, Version: C.Version},
		secrets: map[string]int{},
		missing: map[string]bool{},
		ctx:     ctx,
		cancel:  cancel,
		logDone: make(chan struct{}),
	}
	engine.logSub = kernellog.Subscribe()
	go engine.forwardLogs()
	processSingleton.active = engine
	return engine, nil
}

func (e *mihomoEngine) forwardLogs() {
	defer close(e.logDone)
	for event := range e.logSub {
		level := ringlog.LevelInfo
		switch event.LogLevel {
		case kernellog.WARNING:
			level = ringlog.LevelWarn
		case kernellog.ERROR:
			level = ringlog.LevelError
		}
		ringlog.Push(level, ringlog.SourceKernel, redact.Text(event.Payload))
	}
}

func (e *mihomoEngine) Apply(ctx context.Context, desired Desired) error {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	if e.closed {
		return ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	desired = cloneDesired(desired)
	raw, missing, err := Render(desired)
	if err != nil {
		return err
	}
	newSecrets := collectDesiredSecrets(desired)
	e.registerSecrets(newSecrets)
	var cfg *config.Config
	if err := e.safeCall(func() error {
		var parseErr error
		cfg, parseErr = parseRaw(raw)
		return parseErr
	}); err != nil {
		e.unregisterSecrets(newSecrets)
		if isKernelPanic(err) {
			e.failClosed(err)
			e.scheduleRebuildLocked()
			return errors.New(redact.Error(err))
		}
		return invalid("%s", redact.Error(err))
	}

	if e.hasLast && len(missing) == 0 && len(e.missingSnapshot()) == 0 && selectionOnly(e.last, desired) {
		if err := e.safeCall(func() error { return selectChanged(e.last, desired) }); err != nil {
			e.failClosed(err)
			e.scheduleRebuildLocked()
			return err
		}
		e.setLast(desired)
		e.replaceSecretRegistry(newSecrets)
		e.setReady(desired)
		return nil
	}
	if err := e.applyFullLocked(ctx, desired, raw, cfg); err != nil {
		e.unregisterSecrets(newSecrets)
		e.scheduleRebuildLocked()
		return err
	}
	e.replaceSecretRegistry(newSecrets)
	e.setMissing(missing)
	return nil
}

func parseRaw(raw map[string]any) (*config.Config, error) {
	encoded, err := yaml.Marshal(raw)
	if err != nil {
		return nil, err
	}
	rawConfig, err := config.UnmarshalRawConfig(encoded)
	if err != nil {
		return nil, err
	}
	return config.ParseRawConfig(rawConfig)
}

func (e *mihomoEngine) applyFullLocked(ctx context.Context, desired Desired, _ map[string]any, cfg *config.Config) error {
	e.setState(StateStarting, "")
	if err := e.safeCall(func() error {
		executor.ApplyConfig(cfg, true)
		return nil
	}); err != nil {
		e.failClosed(err)
		return err
	}
	for _, egress := range desired.Egresses {
		if !egress.Enabled {
			continue
		}
		address := net.JoinHostPort(desired.Bind, strconv.Itoa(egress.ListenPort))
		dialer := &net.Dialer{Timeout: listenerProbeTimeout}
		connection, err := dialer.DialContext(ctx, "tcp", address)
		if err != nil {
			err = fmt.Errorf("listener probe failed for egress %s: %w", egress.ID, err)
			e.failClosed(err)
			return errors.New(redact.Error(err))
		}
		_ = connection.Close()
	}
	e.setLast(desired)
	e.setReady(desired)
	return nil
}

func (e *mihomoEngine) Select(egressID, node string) error {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	if e.closed {
		return ErrClosed
	}
	if err := ValidateID(egressID); err != nil {
		return invalid("egress id: %v", err)
	}
	if node == "" || strings.ContainsAny(node, "\x00\r\n") {
		return invalid("node name is invalid")
	}
	if !e.hasLast {
		return fmt.Errorf("%w: egress %s", ErrNotFound, egressID)
	}
	index := -1
	for i := range e.last.Egresses {
		if e.last.Egresses[i].ID == egressID && e.last.Egresses[i].Enabled {
			index = i
			break
		}
	}
	if index < 0 {
		return fmt.Errorf("%w: egress %s", ErrNotFound, egressID)
	}
	name := e.last.Egresses[index].SubscriptionID + "|" + node
	if err := e.safeCall(func() error {
		proxy, found := tunnel.Proxies()[egressID]
		if !found {
			return fmt.Errorf("%w: egress %s", ErrNotFound, egressID)
		}
		selector, ok := proxy.Adapter().(outboundgroup.SelectAble)
		if !ok {
			return fmt.Errorf("egress %s is not selectable", egressID)
		}
		if err := selector.Set(name); err != nil {
			return fmt.Errorf("%w: %s", ErrNodeNotFound, node)
		}
		return nil
	}); err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrNodeNotFound) {
			return err
		}
		e.failClosed(err)
		e.scheduleRebuildLocked()
		return err
	}
	e.last.Egresses[index].NodeName = node
	return nil
}

func selectChanged(previous, next Desired) error {
	previousNodes := make(map[string]string, len(previous.Egresses))
	for _, egress := range previous.Egresses {
		if egress.Enabled {
			previousNodes[egress.ID] = egress.NodeName
		}
	}
	for _, egress := range next.Egresses {
		if !egress.Enabled || previousNodes[egress.ID] == egress.NodeName {
			continue
		}
		proxy, found := tunnel.Proxies()[egress.ID]
		if !found {
			return fmt.Errorf("%w: egress %s", ErrNotFound, egress.ID)
		}
		selector, ok := proxy.Adapter().(outboundgroup.SelectAble)
		if !ok {
			return fmt.Errorf("egress %s is not selectable", egress.ID)
		}
		if err := selector.Set(egress.SubscriptionID + "|" + egress.NodeName); err != nil {
			return fmt.Errorf("%w: %s", ErrNodeNotFound, egress.NodeName)
		}
	}
	return nil
}

// selectionOnly deliberately treats any structural, credential, bind,
// subscription, enablement, or ordering change as a full Apply.
func selectionOnly(previous, next Desired) bool {
	if previous.Bind != next.Bind || previous.ProviderDir != next.ProviderDir || len(previous.Subscriptions) != len(next.Subscriptions) || len(previous.Egresses) != len(next.Egresses) {
		return false
	}
	previousSubs := map[string]bool{}
	for _, sub := range previous.Subscriptions {
		previousSubs[sub.ID] = true
	}
	for _, sub := range next.Subscriptions {
		if !previousSubs[sub.ID] {
			return false
		}
	}
	previousEgresses := make(map[string]Egress, len(previous.Egresses))
	for _, egress := range previous.Egresses {
		previousEgresses[egress.ID] = egress
	}
	for _, egress := range next.Egresses {
		before, found := previousEgresses[egress.ID]
		if !found || !before.Enabled || !egress.Enabled {
			return false
		}
		before.NodeName = egress.NodeName
		if before != egress {
			return false
		}
	}
	return true
}

func (e *mihomoEngine) Nodes(subID string) ([]NodeInfo, error) {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	if e.closed {
		return nil, ErrClosed
	}
	if err := ValidateID(subID); err != nil {
		return nil, invalid("subscription id: %v", err)
	}
	var nodes []NodeInfo
	err := e.safeCall(func() error {
		provider, found := tunnel.Providers()[subID]
		if !found {
			return fmt.Errorf("%w: subscription %s", ErrNotFound, subID)
		}
		proxies := provider.Proxies()
		nodes = make([]NodeInfo, 0, len(proxies))
		for _, proxy := range proxies {
			nodes = append(nodes, NodeInfo{
				Name:  strings.TrimPrefix(proxy.Name(), subID+"|"),
				Type:  proxy.Type().String(),
				Alive: proxy.AliveForTestUrl(C.DefaultTestURL),
			})
		}
		sort.Slice(nodes, func(i, j int) bool { return nodes[i].Name < nodes[j].Name })
		return nil
	})
	if err != nil {
		if isKernelPanic(err) {
			e.failClosed(err)
			e.scheduleRebuildLocked()
			return nil, errors.New(redact.Error(err))
		}
		return nil, err
	}
	return nodes, nil
}

func (e *mihomoEngine) Delay(ctx context.Context, subID, node, testURL string, timeout time.Duration) (int, error) {
	if timeout <= 0 {
		return 0, invalid("delay timeout must be positive")
	}
	parsed, err := url.Parse(testURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return 0, invalid("delay test URL must be an absolute HTTP(S) URL")
	}
	e.opMu.Lock()
	defer e.opMu.Unlock()
	if e.closed {
		return 0, ErrClosed
	}
	var proxy C.Proxy
	if err := e.safeCall(func() error {
		var lookupErr error
		proxy, lookupErr = providerNode(subID, node)
		return lookupErr
	}); err != nil {
		if isKernelPanic(err) {
			e.failClosed(err)
			e.scheduleRebuildLocked()
			return 0, errors.New(redact.Error(err))
		}
		return 0, err
	}
	expectedStatus, err := utils.NewUnsignedRanges[uint16]("*")
	if err != nil {
		return 0, err
	}
	testContext, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var delay uint16
	if err := e.safeCall(func() error {
		var testErr error
		delay, testErr = proxy.URLTest(testContext, testURL, expectedStatus)
		return testErr
	}); err != nil {
		if testContext.Err() != nil {
			return 0, testContext.Err()
		}
		if isKernelPanic(err) {
			e.failClosed(err)
			e.scheduleRebuildLocked()
		}
		return 0, errors.New(redact.Error(err))
	}
	return int(delay), nil
}

func providerNode(subID, node string) (C.Proxy, error) {
	if err := ValidateID(subID); err != nil {
		return nil, invalid("subscription id: %v", err)
	}
	provider, found := tunnel.Providers()[subID]
	if !found {
		return nil, fmt.Errorf("%w: subscription %s", ErrNotFound, subID)
	}
	name := subID + "|" + node
	for _, proxy := range provider.Proxies() {
		if proxy.Name() == name {
			return proxy, nil
		}
	}
	return nil, fmt.Errorf("%w: %s", ErrNodeNotFound, node)
}

func (e *mihomoEngine) ReloadProvider(ctx context.Context, subID string) error {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	if e.closed {
		return ErrClosed
	}
	if err := ValidateID(subID); err != nil {
		return invalid("subscription id: %v", err)
	}
	provider, found := tunnel.Providers()[subID]
	if !found {
		return fmt.Errorf("%w: subscription %s", ErrNotFound, subID)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := e.safeCall(provider.Update); err != nil {
		if isKernelPanic(err) {
			e.failClosed(err)
			e.scheduleRebuildLocked()
		}
		return errors.New(redact.Error(err))
	}
	return ctx.Err()
}

func (e *mihomoEngine) Status() Status {
	e.stateMu.RLock()
	defer e.stateMu.RUnlock()
	status := e.status
	if status.StartedAt != nil {
		started := *status.StartedAt
		status.StartedAt = &started
	}
	return status
}

func (e *mihomoEngine) Close() error {
	e.opMu.Lock()
	if e.closed {
		e.opMu.Unlock()
		return nil
	}
	e.closed = true
	e.cancel()
	e.opMu.Unlock()

	var err error
	if closeErr := e.safeCall(listener.CloseAll); closeErr != nil {
		err = closeErr
	}
	if shutdownErr := e.safeCall(func() error {
		executor.Shutdown()
		return nil
	}); shutdownErr != nil && err == nil {
		err = shutdownErr
	}
	kernellog.UnSubscribe(e.logSub)
	<-e.logDone
	e.unregisterSecrets(e.secrets)
	e.setState(StateDisabled, "")
	e.stateMu.Lock()
	e.status.StartedAt = nil
	e.status.EgressCount = 0
	e.status.ListeningCount = 0
	e.stateMu.Unlock()
	processSingleton.Lock()
	if processSingleton.active == e {
		processSingleton.active = nil
	}
	processSingleton.Unlock()
	return err
}

type kernelPanicError struct{ message string }

func (e *kernelPanicError) Error() string { return e.message }

func isKernelPanic(err error) bool {
	var panicErr *kernelPanicError
	return errors.As(err, &panicErr)
}

func (e *mihomoEngine) safeCall(fn func() error) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			message := redact.Text(fmt.Sprintf("kernel panic: %v", recovered))
			stack := redact.Text(string(debug.Stack()))
			ringlog.Push(ringlog.LevelError, ringlog.SourceKernel, message+"\n"+stack)
			err = &kernelPanicError{message: message}
		}
	}()
	return fn()
}

func (e *mihomoEngine) failClosed(err error) {
	_ = e.safeCall(listener.CloseAll)
	e.setState(StateError, redact.Error(err))
	e.stateMu.Lock()
	e.status.ListeningCount = 0
	e.stateMu.Unlock()
}

func (e *mihomoEngine) scheduleRebuildLocked() {
	if e.retryActive || e.closed {
		return
	}
	e.stateMu.RLock()
	hasLast := e.hasLast
	e.stateMu.RUnlock()
	if !hasLast {
		return
	}
	e.retryActive = true
	go e.rebuildLoop()
}

func (e *mihomoEngine) rebuildLoop() {
	delay := time.Second
	defer func() {
		e.opMu.Lock()
		e.retryActive = false
		e.opMu.Unlock()
	}()
	for {
		timer := time.NewTimer(delay)
		select {
		case <-e.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		e.opMu.Lock()
		if e.closed {
			e.opMu.Unlock()
			return
		}
		e.stateMu.RLock()
		desired := cloneDesired(e.last)
		hasLast := e.hasLast
		e.stateMu.RUnlock()
		if !hasLast {
			e.opMu.Unlock()
			return
		}
		var raw map[string]any
		var missing []string
		var cfg *config.Config
		err := e.safeCall(func() error {
			var buildErr error
			raw, missing, buildErr = Render(desired)
			if buildErr != nil {
				return buildErr
			}
			cfg, buildErr = parseRaw(raw)
			return buildErr
		})
		if err == nil {
			err = e.applyFullLocked(e.ctx, desired, raw, cfg)
		}
		if err == nil {
			e.setMissing(missing)
		}
		e.opMu.Unlock()
		if err == nil {
			return
		}
		if delay < 60*time.Second {
			delay *= 2
			if delay > 60*time.Second {
				delay = 60 * time.Second
			}
		}
	}
}

func (e *mihomoEngine) setLast(desired Desired) {
	e.stateMu.Lock()
	e.last = cloneDesired(desired)
	e.hasLast = true
	e.stateMu.Unlock()
}

func (e *mihomoEngine) setMissing(missing []string) {
	e.stateMu.Lock()
	e.missing = make(map[string]bool, len(missing))
	for _, id := range missing {
		e.missing[id] = true
	}
	e.stateMu.Unlock()
}

func (e *mihomoEngine) missingSnapshot() map[string]bool {
	e.stateMu.RLock()
	defer e.stateMu.RUnlock()
	missing := make(map[string]bool, len(e.missing))
	for id, value := range e.missing {
		missing[id] = value
	}
	return missing
}

func (e *mihomoEngine) setReady(desired Desired) {
	enabled := 0
	for _, egress := range desired.Egresses {
		if egress.Enabled {
			enabled++
		}
	}
	state := StateReady
	if enabled == 0 {
		state = StateDisabled
	}
	e.setState(state, "")
	e.stateMu.Lock()
	e.status.EgressCount = enabled
	e.status.ListeningCount = listener.ListeningCount()
	if enabled > 0 && e.status.StartedAt == nil {
		now := time.Now().UTC()
		e.status.StartedAt = &now
	}
	if enabled == 0 {
		e.status.StartedAt = nil
	}
	e.stateMu.Unlock()
}

func (e *mihomoEngine) setState(state, lastError string) {
	e.stateMu.Lock()
	e.status.State = state
	e.status.LastError = redact.Text(lastError)
	e.status.Version = C.Version
	e.stateMu.Unlock()
}

func cloneDesired(desired Desired) Desired {
	cloned := desired
	cloned.Subscriptions = append([]Subscription(nil), desired.Subscriptions...)
	cloned.Egresses = append([]Egress(nil), desired.Egresses...)
	return cloned
}

func collectDesiredSecrets(desired Desired) map[string]int {
	secrets := map[string]int{}
	for _, egress := range desired.Egresses {
		if !egress.Enabled {
			continue
		}
		secrets[egress.Username]++
		secrets[egress.Password]++
	}
	for _, subscription := range desired.Subscriptions {
		data, err := os.ReadFile(filepath.Join(desired.ProviderDir, subscription.ID+".yaml"))
		if err != nil {
			continue
		}
		var provider struct {
			Proxies []map[string]any `yaml:"proxies"`
		}
		if yaml.Unmarshal(data, &provider) == nil {
			for _, proxy := range provider.Proxies {
				collectSecretValues(proxy, secrets)
			}
		}
	}
	delete(secrets, "")
	return secrets
}

func collectSecretValues(value any, secrets map[string]int) {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			lower := strings.ToLower(key)
			if text, ok := child.(string); ok && (strings.Contains(lower, "password") || strings.Contains(lower, "passwd") || strings.Contains(lower, "token") || strings.Contains(lower, "secret") || strings.Contains(lower, "private-key") || lower == "uuid" || lower == "auth" || lower == "auth_str" || lower == "pre-shared-key") {
				secrets[text]++
			}
			collectSecretValues(child, secrets)
		}
	case []any:
		for _, child := range typed {
			collectSecretValues(child, secrets)
		}
	}
}

func (e *mihomoEngine) registerSecrets(secrets map[string]int) {
	for secret, count := range secrets {
		for range count {
			redact.Register(secret)
		}
	}
}

func (e *mihomoEngine) unregisterSecrets(secrets map[string]int) {
	for secret, count := range secrets {
		for range count {
			redact.Unregister(secret)
		}
	}
}

func (e *mihomoEngine) replaceSecretRegistry(next map[string]int) {
	for secret := range e.secrets {
		redact.Unregister(secret)
	}
	e.secrets = next
}

// Compile-time check keeps the mandatory cross-agent API explicit.
var _ Engine = (*mihomoEngine)(nil)
