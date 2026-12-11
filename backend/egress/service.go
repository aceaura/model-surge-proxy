package egress

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/kernel/engine"
	"github.com/aceaura/model-surge-proxy/backend/probe"
	"github.com/aceaura/model-surge-proxy/backend/redact"
	"github.com/aceaura/model-surge-proxy/backend/ringlog"
	"github.com/aceaura/model-surge-proxy/backend/settings"
	"github.com/aceaura/model-surge-proxy/backend/subscription"
)

type Store interface {
	List(context.Context) ([]Egress, error)
	Get(context.Context, string) (Egress, error)
	Create(context.Context, Egress, int, int) (Egress, error)
	Insert(context.Context, Egress) (Egress, error)
	Update(context.Context, Egress) (Egress, error)
	Delete(context.Context, string) error
	SaveTest(context.Context, string, TestResult) error
	ReassignPorts(context.Context, int, int) (map[string]int, map[string]int, error)
	RestorePorts(context.Context, map[string]int) error
}

type SubscriptionStore interface {
	List(context.Context) ([]subscription.Subscription, error)
}

type Settings interface {
	Get(context.Context) (settings.Settings, error)
}

type Service struct {
	repo          Store
	subscriptions SubscriptionStore
	kernel        engine.Engine
	settings      Settings
	bind          string
	providerDir   string

	writeMu sync.Mutex
	mu      sync.RWMutex
	byID    map[string]Egress
	subs    map[string]subscription.Subscription
	nodes   map[string]map[string]engine.NodeInfo
	loaded  bool
}

func NewService(repo Store, subscriptions SubscriptionStore, kernel engine.Engine, configured Settings, bind, providerDir string) *Service {
	return &Service{repo: repo, subscriptions: subscriptions, kernel: kernel, settings: configured, bind: bind, providerDir: providerDir,
		byID: make(map[string]Egress), subs: make(map[string]subscription.Subscription),
		nodes: make(map[string]map[string]engine.NodeInfo)}
}

func (s *Service) Restore(ctx context.Context) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.restoreLocked(ctx)
}

func (s *Service) restoreLocked(ctx context.Context) error {
	values, err := s.repo.List(ctx)
	if err != nil {
		return err
	}
	subs, err := s.subscriptions.List(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.byID = make(map[string]Egress, len(values))
	for _, value := range values {
		s.byID[value.ID] = value
		redact.Register(value.Username)
		redact.Register(value.Password)
	}
	s.subs = subscriptionMap(subs)
	s.loaded = true
	s.mu.Unlock()
	return s.applyLocked(ctx)
}

func (s *Service) ensureLoaded(ctx context.Context) error {
	s.mu.RLock()
	loaded := s.loaded
	s.mu.RUnlock()
	if loaded {
		return nil
	}
	return s.restoreLocked(ctx)
}

func (s *Service) List(ctx context.Context) ([]View, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.ensureLoaded(ctx); err != nil {
		return nil, err
	}
	s.mu.RLock()
	values := make([]Egress, 0, len(s.byID))
	for _, value := range s.byID {
		values = append(values, value)
	}
	s.mu.RUnlock()
	views := make([]View, 0, len(values))
	for _, value := range values {
		views = append(views, s.view(value))
	}
	return views, nil
}

func (s *Service) Get(ctx context.Context, id string) (View, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.ensureLoaded(ctx); err != nil {
		return View{}, err
	}
	s.mu.RLock()
	value, exists := s.byID[id]
	s.mu.RUnlock()
	if !exists {
		return View{}, apperr.New(apperr.NotFound, fmt.Sprintf("egress %q not found", id))
	}
	return s.view(value), nil
}

func (s *Service) Create(ctx context.Context, value Egress) (View, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.ensureLoaded(ctx); err != nil {
		return View{}, err
	}
	value.Name = strings.TrimSpace(value.Name)
	value.NodeName = strings.TrimSpace(value.NodeName)
	if value.Username == "" && value.Password == "" {
		username, password, err := NewCredentials()
		if err != nil {
			return View{}, apperr.Wrap(apperr.StorageError, "generate egress credentials", err)
		}
		value.Username, value.Password = username, password
	}
	if err := Validate(value); err != nil {
		return View{}, err
	}
	if err := s.requireNode(value.SubscriptionID, value.NodeName); err != nil {
		return View{}, err
	}
	// The port range is a runtime setting: new allocations follow the latest
	// saved range; existing listeners are untouched by range changes.
	configured, err := s.settings.Get(ctx)
	if err != nil {
		return View{}, err
	}
	created, err := s.repo.Create(ctx, value, configured.EgressPortMin, configured.EgressPortMax)
	if err != nil {
		return View{}, err
	}
	s.put(created)
	redact.Register(created.Username)
	redact.Register(created.Password)
	if err := s.applyLocked(ctx); err != nil {
		s.remove(created.ID)
		rollbackCtx, cancel := rollbackContext(ctx)
		deleteErr := s.repo.Delete(rollbackCtx, created.ID)
		rollbackApplyErr := s.applyLocked(rollbackCtx)
		cancel()
		rollbackFailure("create", deleteErr, created.Username, created.Password)
		rollbackFailure("create", rollbackApplyErr, created.Username, created.Password)
		if deleteErr == nil && rollbackApplyErr == nil {
			redact.Unregister(created.Username)
			redact.Unregister(created.Password)
		}
		return View{}, redactedDomain(err, created.Password)
	}
	return s.view(created), nil
}

// ReassignPorts migrates every existing egress into the currently saved port
// range and rebuilds listeners. Old endpoints stop working immediately; a
// failed kernel apply rolls both the database and in-memory state back.
func (s *Service) ReassignPorts(ctx context.Context) (int, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.ensureLoaded(ctx); err != nil {
		return 0, err
	}
	configured, err := s.settings.Get(ctx)
	if err != nil {
		return 0, err
	}
	previous, assigned, err := s.repo.ReassignPorts(ctx, configured.EgressPortMin, configured.EgressPortMax)
	if err != nil {
		return 0, err
	}
	s.setPorts(assigned)
	if err := s.applyLocked(ctx); err != nil {
		s.setPorts(previous)
		rollbackCtx, cancel := rollbackContext(ctx)
		restoreErr := s.repo.RestorePorts(rollbackCtx, previous)
		rollbackApplyErr := s.applyLocked(rollbackCtx)
		cancel()
		rollbackFailure("reassign ports", restoreErr)
		rollbackFailure("reassign ports", rollbackApplyErr)
		return 0, err
	}
	return len(assigned), nil
}

func (s *Service) setPorts(ports map[string]int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, port := range ports {
		value, ok := s.byID[id]
		if !ok {
			continue
		}
		value.ListenPort = port
		s.byID[id] = value
	}
}

func (s *Service) Update(ctx context.Context, id string, patch Patch) (View, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.ensureLoaded(ctx); err != nil {
		return View{}, err
	}
	s.mu.RLock()
	existing, exists := s.byID[id]
	s.mu.RUnlock()
	if !exists {
		return View{}, apperr.New(apperr.NotFound, fmt.Sprintf("egress %q not found", id))
	}
	updated := existing
	updated.Name = strings.TrimSpace(patch.Name)
	updated.SubscriptionID = strings.TrimSpace(patch.SubscriptionID)
	updated.NodeName = strings.TrimSpace(patch.NodeName)
	updated.Username = strings.TrimSpace(patch.Username)
	updated.Enabled = patch.Enabled
	if patch.Password != nil {
		updated.Password = *patch.Password
	}
	if err := Validate(updated); err != nil {
		return View{}, err
	}
	if updated.NodeName != existing.NodeName || updated.SubscriptionID != existing.SubscriptionID {
		if err := s.requireNode(updated.SubscriptionID, updated.NodeName); err != nil {
			return View{}, err
		}
	}
	updated, err := s.repo.Update(ctx, updated)
	if err != nil {
		return View{}, err
	}
	onlySelection := existing.Enabled && updated.Enabled && existing.SubscriptionID == updated.SubscriptionID &&
		existing.NodeName != updated.NodeName && existing.Username == updated.Username && existing.Password == updated.Password
	if onlySelection {
		if err := s.kernel.Select(id, updated.NodeName); err != nil {
			rollbackCtx, cancel := rollbackContext(ctx)
			_, rollbackErr := s.repo.Insert(rollbackCtx, existing)
			cancel()
			rollbackFailure("select", rollbackErr, existing.Username, existing.Password, updated.Password)
			return View{}, apperr.Wrap(apperr.KernelUnavailable, "switch egress node", err)
		}
		s.put(updated)
		return s.view(updated), nil
	}
	s.put(updated)
	redact.Register(updated.Username)
	redact.Register(updated.Password)
	if err := s.applyLocked(ctx); err != nil {
		s.put(existing)
		rollbackCtx, cancel := rollbackContext(ctx)
		_, rollbackStoreErr := s.repo.Insert(rollbackCtx, existing)
		rollbackApplyErr := s.applyLocked(rollbackCtx)
		cancel()
		rollbackFailure("update", rollbackStoreErr, existing.Password, updated.Username, updated.Password)
		rollbackFailure("update", rollbackApplyErr, existing.Password, updated.Username, updated.Password)
		if rollbackStoreErr == nil && rollbackApplyErr == nil {
			redact.Unregister(updated.Username)
			redact.Unregister(updated.Password)
		}
		return View{}, redactedDomain(err, existing.Password, updated.Password)
	}
	redact.Unregister(existing.Username)
	redact.Unregister(existing.Password)
	return s.view(updated), nil
}

func (s *Service) Delete(ctx context.Context, id string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.ensureLoaded(ctx); err != nil {
		return err
	}
	s.mu.RLock()
	existing, exists := s.byID[id]
	s.mu.RUnlock()
	if !exists {
		return apperr.New(apperr.NotFound, fmt.Sprintf("egress %q not found", id))
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	s.remove(id)
	if err := s.applyLocked(ctx); err != nil {
		s.put(existing)
		rollbackCtx, cancel := rollbackContext(ctx)
		_, rollbackStoreErr := s.repo.Insert(rollbackCtx, existing)
		rollbackApplyErr := s.applyLocked(rollbackCtx)
		cancel()
		rollbackFailure("delete", rollbackStoreErr, existing.Username, existing.Password)
		rollbackFailure("delete", rollbackApplyErr, existing.Username, existing.Password)
		return redactedDomain(err, existing.Password)
	}
	redact.Unregister(existing.Username)
	redact.Unregister(existing.Password)
	return nil
}

// SubscriptionChanged reconciles node_missing state after a provider refresh
// or a subscription deletion.
func (s *Service) SubscriptionChanged(ctx context.Context, _ string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.ensureLoaded(ctx); err != nil {
		return err
	}
	return s.applyLocked(ctx)
}

func (s *Service) Test(ctx context.Context, id string) (TestResult, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.ensureLoaded(ctx); err != nil {
		return TestResult{}, err
	}
	s.mu.RLock()
	value, exists := s.byID[id]
	s.mu.RUnlock()
	if !exists {
		return TestResult{}, apperr.New(apperr.NotFound, fmt.Sprintf("egress %q not found", id))
	}
	if !value.Enabled {
		return TestResult{}, apperr.New(apperr.InvalidRequest, "egress is disabled")
	}
	if s.kernel.Status().State != engine.StateReady {
		return TestResult{}, apperr.New(apperr.KernelUnavailable, "kernel is not ready")
	}
	configured, err := s.settings.Get(ctx)
	if err != nil {
		return TestResult{}, err
	}
	host := "127.0.0.1"
	if ip := net.ParseIP(s.bind); ip != nil && !ip.IsUnspecified() && !ip.IsLoopback() {
		host = s.bind
	}
	address := net.JoinHostPort(host, strconv.Itoa(value.ListenPort))
	result := TestResult{At: time.Now().UTC()}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		result.HTTP = convertProbe(probe.HTTP(ctx, address, value.Username, value.Password, configured.TestURL))
	}()
	go func() {
		defer wg.Done()
		result.SOCKS5 = convertProbe(probe.SOCKS5H(ctx, address, value.Username, value.Password, configured.TestURL))
	}()
	wg.Wait()
	if err := s.repo.SaveTest(ctx, id, result); err != nil {
		return TestResult{}, err
	}
	s.mu.Lock()
	value.LastTest = cloneTest(&result)
	s.byID[id] = value
	s.mu.Unlock()
	return result, nil
}

func (s *Service) Endpoint(ctx context.Context, id string, reveal bool) (Endpoint, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.ensureLoaded(ctx); err != nil {
		return Endpoint{}, err
	}
	s.mu.RLock()
	value, exists := s.byID[id]
	s.mu.RUnlock()
	if !exists {
		return Endpoint{}, apperr.New(apperr.NotFound, fmt.Sprintf("egress %q not found", id))
	}
	configured, err := s.settings.Get(ctx)
	if err != nil {
		return Endpoint{}, err
	}
	host := configured.AdvertiseHost
	if host == "" {
		host = "127.0.0.1"
	}
	password := "********"
	if reveal {
		password = value.Password
	}
	endpoint := Endpoint{}
	for _, scheme := range []string{"http", "socks5h"} {
		u := &url.URL{Scheme: scheme, Host: net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(value.ListenPort)),
			User: url.UserPassword(value.Username, password)}
		if scheme == "http" {
			endpoint.HTTPURL = u.String()
		} else {
			endpoint.SOCKS5URL = u.String()
		}
	}
	return endpoint, nil
}

func (s *Service) IDsForNode(subscriptionID, nodeName string) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := []string{}
	for _, value := range s.byID {
		if value.SubscriptionID == subscriptionID && value.NodeName == nodeName {
			ids = append(ids, value.ID)
		}
	}
	return ids
}

func (s *Service) requireNode(subscriptionID, name string) error {
	infos, err := s.kernel.Nodes(subscriptionID)
	if err != nil {
		if errors.Is(err, engine.ErrNotFound) {
			return apperr.New(apperr.InvalidRequest, "subscription_id: 订阅不存在或未加载")
		}
		return apperr.New(apperr.KernelUnavailable, redact.Error(err))
	}
	for _, info := range infos {
		if info.Name == name {
			return nil
		}
	}
	return apperr.New(apperr.InvalidRequest, "node_name: 节点不存在或已失效")
}

func (s *Service) applyLocked(ctx context.Context) error {
	subs, err := s.subscriptions.List(ctx)
	if err != nil {
		return err
	}
	desired := engine.Desired{Bind: s.bind, ProviderDir: s.providerDir, Subscriptions: make([]engine.Subscription, 0, len(subs))}
	for _, sub := range subs {
		desired.Subscriptions = append(desired.Subscriptions, engine.Subscription{ID: sub.ID})
	}
	s.mu.RLock()
	values := make([]Egress, 0, len(s.byID))
	for _, value := range s.byID {
		values = append(values, value)
	}
	s.mu.RUnlock()
	for _, value := range values {
		if !value.Enabled {
			continue
		}
		desired.Egresses = append(desired.Egresses, engine.Egress{ID: value.ID, SubscriptionID: value.SubscriptionID,
			NodeName: value.NodeName, Username: value.Username, Password: value.Password, ListenPort: value.ListenPort, Enabled: true})
	}
	if err := s.kernel.Apply(ctx, desired); err != nil {
		code := apperr.KernelUnavailable
		if errors.Is(err, engine.ErrInvalidConfig) {
			code = apperr.InvalidConfig
		}
		return apperr.Wrap(code, "apply kernel configuration", err)
	}
	// Collect NodeInfo only after Apply has loaded newly added providers. If a
	// provider cannot be enumerated, retain its previous cache fail-closed.
	nextNodes := make(map[string]map[string]engine.NodeInfo, len(subs))
	for _, sub := range subs {
		infos, nodeErr := s.kernel.Nodes(sub.ID)
		if nodeErr != nil {
			s.mu.RLock()
			nextNodes[sub.ID] = s.nodes[sub.ID]
			s.mu.RUnlock()
			continue
		}
		set := make(map[string]engine.NodeInfo, len(infos))
		for _, info := range infos {
			set[info.Name] = info
		}
		nextNodes[sub.ID] = set
	}
	s.mu.Lock()
	s.subs = subscriptionMap(subs)
	s.nodes = nextNodes
	s.mu.Unlock()
	return nil
}

func (s *Service) view(value Egress) View {
	s.mu.RLock()
	sub := s.subs[value.SubscriptionID]
	info, nodeExists := s.nodes[value.SubscriptionID][value.NodeName]
	s.mu.RUnlock()
	status := StatusReady
	switch {
	case !value.Enabled:
		status = StatusDisabled
	case s.kernel.Status().State != engine.StateReady:
		status = StatusKernelUnavailable
	case !nodeExists:
		status = StatusNodeMissing
	case value.LastTest == nil:
		status = StatusUntested
	case !value.LastTest.OK():
		status = StatusTestFailed
	}
	return View{ID: value.ID, Name: value.Name, SubscriptionID: value.SubscriptionID, SubscriptionName: sub.Name,
		NodeName: value.NodeName, NodeType: info.Type, ListenPort: value.ListenPort, Username: value.Username,
		HasPassword: value.Password != "", Enabled: value.Enabled, Status: status, LastTest: cloneTest(value.LastTest),
		CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt}
}

func (s *Service) put(value Egress) {
	s.mu.Lock()
	s.byID[value.ID] = value
	s.mu.Unlock()
}

func (s *Service) remove(id string) {
	s.mu.Lock()
	delete(s.byID, id)
	s.mu.Unlock()
}

func subscriptionMap(values []subscription.Subscription) map[string]subscription.Subscription {
	out := make(map[string]subscription.Subscription, len(values))
	for _, value := range values {
		out[value.ID] = value
	}
	return out
}

func convertProbe(result probe.Result) ProbeResult {
	return ProbeResult{OK: result.OK, LatencyMS: result.LatencyMS, Error: redact.Text(result.Error)}
}

func cloneTest(result *TestResult) *TestResult {
	if result == nil {
		return nil
	}
	copy := *result
	return &copy
}

func rollbackContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
}

func rollbackFailure(operation string, err error, secrets ...string) {
	if err == nil {
		return
	}
	ringlog.Push(ringlog.LevelError, "egress", operation+" rollback failed: "+redact.Error(err, secrets...))
}

func redactedDomain(err error, secrets ...string) error {
	var domain *apperr.Error
	if errors.As(err, &domain) {
		return apperr.WithRefs(apperr.New(domain.Code, redact.Text(domain.Message, secrets...)), domain.Refs)
	}
	return apperr.New(apperr.KernelUnavailable, redact.Error(err, secrets...))
}
