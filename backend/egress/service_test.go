package egress

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/internal/testkit"
	"github.com/aceaura/model-surge-proxy/backend/kernel/engine"
	"github.com/aceaura/model-surge-proxy/backend/settings"
	"github.com/aceaura/model-surge-proxy/backend/subscription"
)

type memoryEgressStore struct {
	mu     sync.Mutex
	values map[string]Egress
	next   int
}

func newMemoryEgressStore() *memoryEgressStore {
	return &memoryEgressStore{values: make(map[string]Egress)}
}

func (m *memoryEgressStore) List(context.Context) ([]Egress, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Egress, 0, len(m.values))
	for _, value := range m.values {
		out = append(out, value)
	}
	return out, nil
}

func (m *memoryEgressStore) Get(_ context.Context, id string) (Egress, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	value, ok := m.values[id]
	if !ok {
		return Egress{}, apperr.New(apperr.NotFound, "not found")
	}
	return value, nil
}

func (m *memoryEgressStore) Create(_ context.Context, value Egress, minPort, maxPort int) (Egress, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.next++
	value.ID = fmt.Sprintf("egr_%d", m.next)
	used := make(map[int]bool)
	for _, existing := range m.values {
		used[existing.ListenPort] = true
	}
	for port := minPort; port <= maxPort; port++ {
		if !used[port] {
			value.ListenPort = port
			break
		}
	}
	now := time.Now().UTC()
	value.CreatedAt, value.UpdatedAt = now, now
	m.values[value.ID] = value
	return value, nil
}

func (m *memoryEgressStore) Insert(_ context.Context, value Egress) (Egress, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.values[value.ID] = value
	return value, nil
}

func (m *memoryEgressStore) Update(_ context.Context, value Egress) (Egress, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.values[value.ID]; !ok {
		return Egress{}, apperr.New(apperr.NotFound, "not found")
	}
	value.UpdatedAt = time.Now().UTC()
	m.values[value.ID] = value
	return value, nil
}

func (m *memoryEgressStore) Delete(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.values, id)
	return nil
}

func (m *memoryEgressStore) SaveTest(_ context.Context, id string, result TestResult) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	value := m.values[id]
	value.LastTest = cloneTest(&result)
	m.values[id] = value
	return nil
}

type subscriptionList []subscription.Subscription

func (s subscriptionList) List(context.Context) ([]subscription.Subscription, error) {
	return append([]subscription.Subscription(nil), s...), nil
}

type staticSettings settings.Settings

func (s staticSettings) Get(context.Context) (settings.Settings, error) {
	return settings.Settings(s), nil
}

func newTestService(t *testing.T) (*Service, *memoryEgressStore, *testkit.FakeEngine) {
	t.Helper()
	repo := newMemoryEgressStore()
	kernel := testkit.NewFakeEngine()
	kernel.SetNodes("sub", engine.NodeInfo{Name: "node-a", Type: "ss", Alive: true}, engine.NodeInfo{Name: "node-b", Type: "vmess", Alive: true})
	subs := subscriptionList{{ID: "sub", Name: "subscription", URL: "https://example.com/secret"}}
	service := NewService(repo, subs, kernel, staticSettings{AdvertiseHost: "proxy.example.com", TestURL: "http://test.local/204", EgressPortMin: 17890, EgressPortMax: 17999}, "0.0.0.0", t.TempDir())
	if err := service.Restore(context.Background()); err != nil {
		t.Fatal(err)
	}
	return service, repo, kernel
}

func validEgress() Egress {
	return Egress{Name: "office", SubscriptionID: "sub", NodeName: "node-a", Username: "user-name", Password: "password-secret", Enabled: true}
}

func patchFor(value Egress) Patch {
	password := value.Password
	return Patch{Name: value.Name, SubscriptionID: value.SubscriptionID, NodeName: value.NodeName, Username: value.Username, Password: &password, Enabled: value.Enabled}
}

func TestCreateSelectDisableAndSafeViews(t *testing.T) {
	service, _, kernel := newTestService(t)
	view, err := service.Create(context.Background(), validEgress())
	if err != nil {
		t.Fatal(err)
	}
	if view.Status != StatusUntested || view.ListenPort != 17890 || !view.HasPassword {
		t.Fatalf("created view = %+v", view)
	}
	encoded, err := json.Marshal(view)
	if err != nil || bytes.Contains(encoded, []byte("password-secret")) || bytes.Contains(encoded, []byte("Password")) || bytes.Contains(encoded, []byte("example.com/secret")) {
		t.Fatalf("unsafe view JSON = %s, %v", encoded, err)
	}
	if len(kernel.Desired) != 2 { // Initial empty Restore plus Create.
		t.Fatalf("Apply calls = %d", len(kernel.Desired))
	}
	created, _ := service.Get(context.Background(), view.ID)
	patch := patchFor(validEgress())
	patch.NodeName = "node-b"
	updated, err := service.Update(context.Background(), view.ID, patch)
	if err != nil || updated.NodeName != "node-b" || len(kernel.Selections) != 1 || len(kernel.Desired) != 2 {
		t.Fatalf("node-only update = %+v, selections=%#v applies=%d err=%v", updated, kernel.Selections, len(kernel.Desired), err)
	}
	patch = patchFor(validEgress())
	patch.Enabled = false
	updated, err = service.Update(context.Background(), view.ID, patch)
	if err != nil || updated.Status != StatusDisabled || len(kernel.Desired) != 3 {
		t.Fatalf("disable update = %+v, applies=%d err=%v", updated, len(kernel.Desired), err)
	}
	if last := kernel.Desired[len(kernel.Desired)-1]; len(last.Egresses) != 0 {
		t.Fatalf("disabled egress remained in Desired: %+v", last.Egresses)
	}
	created = updated
	if created.Name == "" {
		t.Fatal("unreachable")
	}
}

func TestCredentialOnlyUpdateForcesFullApply(t *testing.T) {
	service, _, kernel := newTestService(t)
	view, err := service.Create(context.Background(), validEgress())
	if err != nil {
		t.Fatal(err)
	}
	applies := len(kernel.Desired)
	patch := patchFor(validEgress())
	patch.Username = "new-user-name"
	password := "new-password-secret"
	patch.Password = &password
	updated, err := service.Update(context.Background(), view.ID, patch)
	if err != nil {
		t.Fatal(err)
	}
	if !updated.HasPassword || len(kernel.Desired) != applies+1 || len(kernel.Selections) != 0 {
		t.Fatalf("credential update used Select: view=%+v applies=%d selections=%d", updated, len(kernel.Desired), len(kernel.Selections))
	}
	last := kernel.Desired[len(kernel.Desired)-1]
	if len(last.Egresses) != 1 || last.Egresses[0].Username != patch.Username || last.Egresses[0].Password != password || last.Egresses[0].NodeName != validEgress().NodeName {
		t.Fatalf("credential update Desired = %+v", last.Egresses)
	}
}

func TestFailedApplyRestoresRuntimeAndStore(t *testing.T) {
	service, repo, kernel := newTestService(t)
	view, err := service.Create(context.Background(), validEgress())
	if err != nil {
		t.Fatal(err)
	}
	before, err := repo.Get(context.Background(), view.ID)
	if err != nil {
		t.Fatal(err)
	}
	applies := len(kernel.Desired)
	candidateCalls := 0
	kernel.ApplyFunc = func(context.Context, engine.Desired) error {
		candidateCalls++
		if candidateCalls == 1 {
			return errors.New("candidate listener failed")
		}
		return nil
	}
	patch := patchFor(validEgress())
	patch.Username = "changed-user-name"
	if _, err := service.Update(context.Background(), view.ID, patch); err == nil {
		t.Fatal("failed update unexpectedly succeeded")
	}
	stored, err := repo.Get(context.Background(), view.ID)
	if err != nil || stored.Username != validEgress().Username || !stored.CreatedAt.Equal(before.CreatedAt) || !stored.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("store rollback = %+v, original timestamps=%v/%v, err=%v", stored, before.CreatedAt, before.UpdatedAt, err)
	}
	if candidateCalls != 2 || len(kernel.Desired) != applies+1 {
		t.Fatalf("rollback Apply calls=%d records=%d, want candidate failure plus restored old state", candidateCalls, len(kernel.Desired))
	}
	last := kernel.Desired[len(kernel.Desired)-1]
	if len(last.Egresses) != 1 || last.Egresses[0].Username != validEgress().Username {
		t.Fatalf("runtime rollback Desired = %+v", last.Egresses)
	}
}

func TestInvalidKernelConfigKeepsDomainError(t *testing.T) {
	service, _, kernel := newTestService(t)
	kernel.ApplyErr = fmt.Errorf("render: %w", engine.ErrInvalidConfig)
	_, err := service.Create(context.Background(), validEgress())
	if apperr.CodeOf(err) != apperr.InvalidConfig {
		t.Fatalf("invalid config was mapped to %v", err)
	}
}

func TestStatusMatrixAndEndpointReveal(t *testing.T) {
	service, repo, kernel := newTestService(t)
	view, err := service.Create(context.Background(), validEgress())
	if err != nil {
		t.Fatal(err)
	}
	endpoint, err := service.Endpoint(context.Background(), view.ID, false)
	masked, _ := url.Parse(endpoint.HTTPURL)
	maskedPassword, _ := masked.User.Password()
	if err != nil || maskedPassword != "********" || !strings.HasPrefix(endpoint.SOCKS5URL, "socks5h://") {
		t.Fatalf("masked endpoint = %+v, %v", endpoint, err)
	}
	revealed, err := service.Endpoint(context.Background(), view.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := url.Parse(revealed.HTTPURL)
	password, _ := parsed.User.Password()
	if password != "password-secret" || parsed.Hostname() != "proxy.example.com" {
		t.Fatalf("revealed endpoint = %q", revealed.HTTPURL)
	}

	stored, _ := repo.Get(context.Background(), view.ID)
	stored.LastTest = &TestResult{At: time.Now(), HTTP: ProbeResult{OK: true}, SOCKS5: ProbeResult{OK: true}}
	repo.values[view.ID] = stored
	service.put(stored)
	if got, _ := service.Get(context.Background(), view.ID); got.Status != StatusReady {
		t.Fatalf("ready status = %s", got.Status)
	}
	stored.LastTest.HTTP.OK = false
	repo.values[view.ID] = stored
	service.put(stored)
	if got, _ := service.Get(context.Background(), view.ID); got.Status != StatusTestFailed {
		t.Fatalf("failed status = %s", got.Status)
	}
	kernel.SetNodes("sub")
	if err := service.SubscriptionChanged(context.Background(), "sub"); err != nil {
		t.Fatal(err)
	}
	if got, _ := service.Get(context.Background(), view.ID); got.Status != StatusNodeMissing {
		t.Fatalf("missing status = %s", got.Status)
	}
	kernel.StatusValue.State = engine.StateError
	if got, _ := service.Get(context.Background(), view.ID); got.Status != StatusKernelUnavailable {
		t.Fatalf("kernel status = %s", got.Status)
	}
}

func TestMutationRollback(t *testing.T) {
	t.Run("create", func(t *testing.T) {
		service, repo, kernel := newTestService(t)
		kernel.ApplyErr = errors.New("apply password-secret failed")
		_, err := service.Create(context.Background(), validEgress())
		if err == nil || strings.Contains(err.Error(), "password-secret") || len(repo.values) != 0 {
			t.Fatalf("create rollback: values=%d err=%v", len(repo.values), err)
		}
	})
	t.Run("update", func(t *testing.T) {
		service, repo, kernel := newTestService(t)
		view, err := service.Create(context.Background(), validEgress())
		if err != nil {
			t.Fatal(err)
		}
		kernel.ApplyErr = errors.New("apply failed")
		patch := patchFor(validEgress())
		patch.Name = "changed"
		if _, err := service.Update(context.Background(), view.ID, patch); err == nil {
			t.Fatal("failed update unexpectedly succeeded")
		}
		stored, _ := repo.Get(context.Background(), view.ID)
		if stored.Name != "office" {
			t.Fatalf("database update was not rolled back: %+v", stored)
		}
	})
	t.Run("select", func(t *testing.T) {
		service, repo, kernel := newTestService(t)
		view, _ := service.Create(context.Background(), validEgress())
		kernel.SelectErr = errors.New("select failed")
		patch := patchFor(validEgress())
		patch.NodeName = "node-b"
		if _, err := service.Update(context.Background(), view.ID, patch); apperr.CodeOf(err) != apperr.KernelUnavailable {
			t.Fatalf("select error = %v", err)
		}
		stored, _ := repo.Get(context.Background(), view.ID)
		if stored.NodeName != "node-a" {
			t.Fatalf("database selection was not rolled back: %+v", stored)
		}
	})
	t.Run("delete", func(t *testing.T) {
		service, repo, kernel := newTestService(t)
		view, _ := service.Create(context.Background(), validEgress())
		kernel.ApplyErr = errors.New("apply failed")
		if err := service.Delete(context.Background(), view.ID); err == nil {
			t.Fatal("failed delete unexpectedly succeeded")
		}
		if _, err := repo.Get(context.Background(), view.ID); err != nil {
			t.Fatalf("database delete was not rolled back: %v", err)
		}
	})
}

func TestUpdateNilPasswordPreserved(t *testing.T) {
	service, repo, _ := newTestService(t)
	view, err := service.Create(context.Background(), validEgress())
	if err != nil {
		t.Fatal(err)
	}
	patch := patchFor(validEgress())
	patch.Password = nil
	updated, err := service.Update(context.Background(), view.ID, patch)
	if err != nil || !updated.HasPassword {
		t.Fatalf("nil-password update = %+v, %v", updated, err)
	}
	stored, err := repo.Get(context.Background(), view.ID)
	if err != nil || stored.Password != "password-secret" {
		t.Fatalf("nil password replaced stored credential: %v", err)
	}
}

func TestRestoreCachesNodesAfterApply(t *testing.T) {
	repo := newMemoryEgressStore()
	kernel := testkit.NewFakeEngine()
	kernel.ApplyFunc = func(_ context.Context, _ engine.Desired) error {
		kernel.SetNodes("sub", engine.NodeInfo{Name: "loaded-by-apply", Type: "ss"})
		return nil
	}
	service := NewService(repo, subscriptionList{{ID: "sub", Name: "main"}}, kernel, staticSettings{}, "127.0.0.1", t.TempDir())
	if err := service.Restore(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, exists := service.nodes["sub"]["loaded-by-apply"]; !exists {
		t.Fatal("node cache was collected before Apply loaded the provider")
	}
}

func TestUnknownSubscriptionIsInvalidRequest(t *testing.T) {
	service, _, kernel := newTestService(t)
	kernel.NodesErr = engine.ErrNotFound
	_, err := service.Create(context.Background(), validEgress())
	if apperr.CodeOf(err) != apperr.InvalidRequest {
		t.Fatalf("unknown subscription error = %v", err)
	}
}

func TestCredentialsAndValidation(t *testing.T) {
	username, password, err := CredentialsFrom(bytes.NewReader(make([]byte, 36)))
	if err != nil || username != "msp_00000000" || len(password) != 43 {
		t.Fatalf("credentials = %q, %q, %v", username, password, err)
	}
	if _, _, err := CredentialsFrom(bytes.NewReader(nil)); err == nil {
		t.Fatal("short random reader unexpectedly succeeded")
	}
	valid := validEgress()
	if err := Validate(valid); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*Egress){
		func(value *Egress) { value.Name = "" },
		func(value *Egress) { value.SubscriptionID = "../sub" },
		func(value *Egress) { value.NodeName = "bad\nnode" },
		func(value *Egress) { value.Username = "short" },
		func(value *Egress) { value.Password = "contains:colon" },
	} {
		value := valid
		mutate(&value)
		if err := Validate(value); apperr.CodeOf(err) != apperr.InvalidRequest {
			t.Errorf("Validate(%+v) error = %v", value, err)
		}
	}
}

func (m *memoryEgressStore) ReassignPorts(_ context.Context, minPort, maxPort int) (map[string]int, map[string]int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	used := map[int]bool{}
	for _, value := range m.values {
		used[value.ListenPort] = true
	}
	previous := map[string]int{}
	assigned := map[string]int{}
	next := minPort
	for id, value := range m.values {
		for next <= maxPort && used[next] {
			next++
		}
		if next > maxPort {
			return nil, nil, apperr.New(apperr.InvalidRequest, "port_range: 范围内空闲端口不足，无法迁移全部出口")
		}
		previous[id] = value.ListenPort
		value.ListenPort = next
		m.values[id] = value
		assigned[id] = next
		used[next] = true
		next++
	}
	return previous, assigned, nil
}

func (m *memoryEgressStore) RestorePorts(_ context.Context, previous map[string]int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, port := range previous {
		value := m.values[id]
		value.ListenPort = port
		m.values[id] = value
	}
	return nil
}

func TestReassignPortsMigratesExistingEgress(t *testing.T) {
	service, _, _ := newTestService(t)
	ctx := context.Background()
	created, err := service.Create(ctx, validEgress())
	if err != nil {
		t.Fatal(err)
	}
	if created.ListenPort != 17890 {
		t.Fatalf("initial port = %d", created.ListenPort)
	}
	reassigned, err := service.ReassignPorts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if reassigned != 1 {
		t.Fatalf("reassigned = %d", reassigned)
	}
	view, err := service.Get(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.ListenPort == 17890 {
		t.Fatal("egress port must move to a free port within the range")
	}
}
