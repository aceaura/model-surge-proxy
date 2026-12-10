package subscription

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/internal/testkit"
	"github.com/aceaura/model-surge-proxy/backend/kernel/engine"
	"github.com/aceaura/model-surge-proxy/backend/redact"
)

type memoryStore struct {
	mu              sync.Mutex
	values          map[string]Subscription
	refs            map[string][]string
	next            int
	fetches         int
	failNextSuccess error
}

func newMemoryStore() *memoryStore {
	return &memoryStore{values: make(map[string]Subscription), refs: make(map[string][]string)}
}

func (m *memoryStore) List(_ context.Context) ([]Subscription, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Subscription, 0, len(m.values))
	for _, value := range m.values {
		out = append(out, value)
	}
	return out, nil
}

func (m *memoryStore) Get(_ context.Context, id string) (Subscription, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	value, ok := m.values[id]
	if !ok {
		return Subscription{}, apperr.New(apperr.NotFound, "not found")
	}
	return value, nil
}

func (m *memoryStore) Create(_ context.Context, value Subscription) (Subscription, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.next++
	if value.ID == "" {
		value.ID = fmt.Sprintf("sub_%d", m.next)
	}
	now := time.Now().UTC()
	value.CreatedAt, value.UpdatedAt = now, now
	m.values[value.ID] = value
	return value, nil
}

func (m *memoryStore) Insert(_ context.Context, value Subscription) (Subscription, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.values[value.ID] = value
	return value, nil
}

func (m *memoryStore) Update(_ context.Context, value Subscription) (Subscription, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.values[value.ID]; !ok {
		return Subscription{}, apperr.New(apperr.NotFound, "not found")
	}
	value.UpdatedAt = time.Now().UTC()
	m.values[value.ID] = value
	return value, nil
}

func (m *memoryStore) Delete(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.values, id)
	return nil
}

func (m *memoryStore) Refs(_ context.Context, id string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.refs[id]...), nil
}

func (m *memoryStore) RecordResult(_ context.Context, id string, count int, okAt time.Time, resultErr error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if resultErr == nil && m.failNextSuccess != nil {
		err := m.failNextSuccess
		m.failNextSuccess = nil
		return err
	}
	value := m.values[id]
	if resultErr != nil {
		value.LastError = redact.Error(resultErr, value.URL)
		now := time.Now().UTC()
		value.LastErrorAt = &now
	} else {
		value.NodeCount = count
		value.UpdatedOKAt = &okAt
		value.LastError, value.LastErrorAt = "", nil
	}
	m.values[id] = value
	return nil
}

type fetchResult struct {
	body string
	err  error
}

type queueFetcher struct {
	mu      sync.Mutex
	results []fetchResult
	calls   int
}

func (f *queueFetcher) Fetch(_ context.Context, _ string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if len(f.results) == 0 {
		return nil, errors.New("no fetch result")
	}
	result := f.results[0]
	f.results = f.results[1:]
	return []byte(result.body), result.err
}

func validSubscription(url string) Subscription {
	return Subscription{Name: "main", URL: url, AutoUpdate: true, IntervalMinutes: 60}
}

func TestCreatePersistsFailedInitialRefreshWithoutSecrets(t *testing.T) {
	repo := newMemoryStore()
	secretURL := "https://example.com/private/path?token=subscription-secret"
	fetcher := &queueFetcher{results: []fetchResult{{err: fmt.Errorf("fetch %s failed", secretURL)}}}
	service := NewService(repo, testkit.NewFakeEngine(), fetcher, t.TempDir())
	view, err := service.Create(context.Background(), validSubscription(secretURL))
	if err == nil {
		t.Fatal("failed initial fetch unexpectedly succeeded")
	}
	if !view.HasURL || view.URLHost != "example.com" {
		t.Fatalf("created view = %+v", view)
	}
	stored, getErr := repo.Get(context.Background(), view.ID)
	if getErr != nil || stored.URL != secretURL {
		t.Fatalf("failed create was not persisted: %+v, %v", stored, getErr)
	}
	if strings.Contains(view.LastError, secretURL) || strings.Contains(view.LastError, "subscription-secret") {
		t.Fatalf("subscription URL leaked in view error: %q", view.LastError)
	}
}

func TestRefreshFailureRestoresPreviousProvider(t *testing.T) {
	for _, failure := range []string{"reload", "reconcile"} {
		t.Run(failure, func(t *testing.T) {
			repo := newMemoryStore()
			fetcher := &queueFetcher{results: []fetchResult{{body: testClashYAML}}}
			kernel := testkit.NewFakeEngine()
			kernel.SetNodes("sub_1", engine.NodeInfo{Name: "node-a", Type: "ss", Alive: true})
			dir := t.TempDir()
			service := NewService(repo, kernel, fetcher, dir)
			view, err := service.Create(context.Background(), validSubscription("https://example.com/feed"))
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, view.ID+".yaml")
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			fetcher.results = []fetchResult{{body: strings.Replace(testClashYAML, "node-a", "node-b", 1)}}
			if failure == "reload" {
				kernel.ReloadErr = errors.New("reload failed")
			} else {
				service.SetAfterChange(func(context.Context, string) error { return errors.New("reconcile failed") })
			}
			if _, err := service.Refresh(context.Background(), view.ID); err == nil {
				t.Fatal("failed refresh unexpectedly succeeded")
			}
			after, err := os.ReadFile(path)
			if err != nil || string(after) != string(before) {
				t.Fatalf("provider changed after failed refresh: before=%q after=%q err=%v", before, after, err)
			}
		})
	}
}

func TestDeleteReferencesAndScheduledSync(t *testing.T) {
	repo := newMemoryStore()
	value, _ := repo.Create(context.Background(), validSubscription("https://example.com/feed"))
	repo.refs[value.ID] = []string{"egress-a"}
	service := NewService(repo, testkit.NewFakeEngine(), &queueFetcher{}, t.TempDir())
	if err := service.Delete(context.Background(), value.ID); apperr.CodeOf(err) != apperr.InUse {
		t.Fatalf("delete in-use error = %v", err)
	}

	old := time.Now().UTC().Add(-2 * time.Hour)
	value.UpdatedAt = old
	value.CreatedAt = old
	repo.values[value.ID] = value
	fetcher := &queueFetcher{results: []fetchResult{{body: testClashYAML}}}
	kernel := testkit.NewFakeEngine()
	kernel.SetNodes(value.ID, engine.NodeInfo{Name: "node-a", Type: "ss", Alive: true})
	service = NewService(repo, kernel, fetcher, t.TempDir())
	if err := service.SyncOnce(context.Background(), time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if fetcher.calls != 1 {
		t.Fatalf("due subscription fetches = %d", fetcher.calls)
	}
	value.AutoUpdate = false
	repo.values[value.ID] = value
	if err := service.SyncOnce(context.Background(), time.Now().UTC().Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if fetcher.calls != 1 {
		t.Fatal("disabled auto-update subscription was fetched")
	}
}

func TestCreateInstallsProviderMissingFromKernel(t *testing.T) {
	repo := newMemoryStore()
	fetcher := &queueFetcher{results: []fetchResult{{body: testClashYAML}}}
	kernel := testkit.NewFakeEngine()
	kernel.ReloadErr = fmt.Errorf("wrapped: %w", engine.ErrNotFound)
	service := NewService(repo, kernel, fetcher, t.TempDir())
	reconciliations := 0
	service.SetAfterChange(func(_ context.Context, id string) error {
		reconciliations++
		kernel.ReloadErr = nil
		kernel.SetNodes(id, engine.NodeInfo{Name: "node-a", Type: "ss", Alive: true})
		return nil
	})
	view, err := service.Create(context.Background(), validSubscription("https://example.com/feed"))
	if err != nil || reconciliations != 1 || view.NodeCount != 1 {
		t.Fatalf("initial provider reconciliation: view=%+v calls=%d err=%v", view, reconciliations, err)
	}
}

func TestRefreshFailureReconcilesRestoredSnapshot(t *testing.T) {
	repo := newMemoryStore()
	fetcher := &queueFetcher{results: []fetchResult{{body: testClashYAML}}}
	kernel := testkit.NewFakeEngine()
	kernel.SetNodes("sub_1", engine.NodeInfo{Name: "node-a", Type: "ss", Alive: true})
	dir := t.TempDir()
	service := NewService(repo, kernel, fetcher, dir)
	view, err := service.Create(context.Background(), validSubscription("https://example.com/feed"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, view.ID+".yaml")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fetcher.results = []fetchResult{{body: strings.Replace(testClashYAML, "node-a", "node-b", 1)}}
	requestCtx, cancelRequest := context.WithCancel(context.Background())
	defer cancelRequest()
	var snapshots []string
	service.SetAfterChange(func(callbackCtx context.Context, _ string) error {
		contents, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		snapshots = append(snapshots, string(contents))
		if len(snapshots) == 1 {
			cancelRequest()
			return requestCtx.Err()
		}
		if callbackCtx.Err() != nil {
			return errors.New("rollback inherited canceled request context")
		}
		return nil
	})
	if _, err := service.Refresh(requestCtx, view.ID); err == nil {
		t.Fatal("failed refresh unexpectedly succeeded")
	}
	if len(snapshots) != 2 || snapshots[0] == string(before) || snapshots[1] != string(before) {
		t.Fatalf("rollback did not reconcile old snapshot: calls=%d equal-old=%v", len(snapshots), snapshots)
	}
}

func TestRefreshValidatesNodesBeforeCandidateReconciliation(t *testing.T) {
	repo := newMemoryStore()
	fetcher := &queueFetcher{results: []fetchResult{{body: testClashYAML}}}
	kernel := testkit.NewFakeEngine()
	kernel.SetNodes("sub_1", engine.NodeInfo{Name: "node-a", Type: "ss", Alive: true})
	dir := t.TempDir()
	service := NewService(repo, kernel, fetcher, dir)
	view, err := service.Create(context.Background(), validSubscription("https://example.com/feed"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, view.ID+".yaml")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fetcher.results = []fetchResult{{body: strings.Replace(testClashYAML, "node-a", "node-b", 1)}}
	kernel.NodesErr = errors.New("enumerate candidate nodes failed")
	var snapshots []string
	service.SetAfterChange(func(context.Context, string) error {
		contents, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		snapshots = append(snapshots, string(contents))
		return nil
	})
	if _, err := service.Refresh(context.Background(), view.ID); err == nil {
		t.Fatal("node enumeration failure unexpectedly succeeded")
	}
	if len(snapshots) != 1 || snapshots[0] != string(before) {
		t.Fatalf("candidate reached egress reconciliation before validation: %#v", snapshots)
	}
}

func TestRefreshMetadataFailureRestoresProvider(t *testing.T) {
	repo := newMemoryStore()
	fetcher := &queueFetcher{results: []fetchResult{{body: testClashYAML}}}
	kernel := testkit.NewFakeEngine()
	kernel.SetNodes("sub_1", engine.NodeInfo{Name: "node-a", Type: "ss", Alive: true})
	dir := t.TempDir()
	service := NewService(repo, kernel, fetcher, dir)
	view, err := service.Create(context.Background(), validSubscription("https://example.com/feed"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, view.ID+".yaml")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fetcher.results = []fetchResult{{body: strings.Replace(testClashYAML, "node-a", "node-b", 1)}}
	repo.failNextSuccess = errors.New("metadata write failed")
	var snapshots []string
	service.SetAfterChange(func(context.Context, string) error {
		contents, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		snapshots = append(snapshots, string(contents))
		return nil
	})
	if _, err := service.Refresh(context.Background(), view.ID); apperr.CodeOf(err) != apperr.StorageError {
		t.Fatalf("metadata failure = %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) || len(snapshots) != 2 || snapshots[1] != string(before) {
		t.Fatalf("metadata failure did not restore and reconcile old provider: calls=%d equal=%v err=%v", len(snapshots), string(after) == string(before), err)
	}
}

func TestUpdateReconcilesNameAndRollsBackExactSubscription(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("fail=%v", fail), func(t *testing.T) {
			repo := newMemoryStore()
			existing, err := repo.Create(context.Background(), validSubscription("https://example.com/feed"))
			if err != nil {
				t.Fatal(err)
			}
			service := NewService(repo, testkit.NewFakeEngine(), &queueFetcher{}, t.TempDir())
			calls := 0
			service.SetAfterChange(func(ctx context.Context, id string) error {
				calls++
				latest, getErr := repo.Get(ctx, id)
				if getErr != nil || latest.Name != "renamed" {
					return fmt.Errorf("callback observed stale subscription: %+v, %v", latest, getErr)
				}
				if fail {
					return errors.New("reconcile failed")
				}
				return nil
			})
			updated, err := service.Update(context.Background(), existing.ID, Patch{Name: "renamed", AutoUpdate: true, IntervalMinutes: 60})
			stored, getErr := repo.Get(context.Background(), existing.ID)
			if getErr != nil {
				t.Fatal(getErr)
			}
			if fail {
				if err == nil || calls != 1 || stored.Name != existing.Name || !stored.UpdatedAt.Equal(existing.UpdatedAt) {
					t.Fatalf("failed update rollback: updated=%+v stored=%+v calls=%d err=%v", updated, stored, calls, err)
				}
				return
			}
			if err != nil || calls != 1 || updated.Name != "renamed" || stored.Name != "renamed" {
				t.Fatalf("successful update: updated=%+v stored=%+v calls=%d err=%v", updated, stored, calls, err)
			}
		})
	}
}

func TestDeleteRollbackRestoresExactSubscription(t *testing.T) {
	repo := newMemoryStore()
	fetcher := &queueFetcher{results: []fetchResult{{body: testClashYAML}}}
	kernel := testkit.NewFakeEngine()
	kernel.SetNodes("sub_1", engine.NodeInfo{Name: "node-a", Type: "ss", Alive: true})
	service := NewService(repo, kernel, fetcher, t.TempDir())
	view, err := service.Create(context.Background(), validSubscription("https://example.com/feed"))
	if err != nil {
		t.Fatal(err)
	}
	existing, err := repo.Get(context.Background(), view.ID)
	if err != nil {
		t.Fatal(err)
	}
	existing.CreatedAt = time.Date(2025, 1, 2, 3, 4, 5, 6, time.UTC)
	existing.UpdatedAt = existing.CreatedAt.Add(time.Hour)
	repo.values[existing.ID] = existing
	service.SetAfterChange(func(context.Context, string) error { return errors.New("delete reconciliation failed") })
	if err := service.Delete(context.Background(), existing.ID); err == nil {
		t.Fatal("failed delete unexpectedly succeeded")
	}
	restored, err := repo.Get(context.Background(), existing.ID)
	if err != nil || !restored.CreatedAt.Equal(existing.CreatedAt) || !restored.UpdatedAt.Equal(existing.UpdatedAt) {
		t.Fatalf("delete rollback changed row: restored=%+v original=%+v err=%v", restored, existing, err)
	}
}

type blockingFetcher struct {
	started chan struct{}
	release chan struct{}
	active  atomic.Int32
	max     atomic.Int32
	once    sync.Once
}

func (f *blockingFetcher) Fetch(ctx context.Context, _ string) ([]byte, error) {
	active := f.active.Add(1)
	defer f.active.Add(-1)
	for {
		previous := f.max.Load()
		if active <= previous || f.max.CompareAndSwap(previous, active) {
			break
		}
	}
	f.once.Do(func() { close(f.started) })
	select {
	case <-f.release:
		return []byte(testClashYAML), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestConcurrentRefreshIsSingleFlight(t *testing.T) {
	repo := newMemoryStore()
	value, _ := repo.Create(context.Background(), validSubscription("https://example.com/feed"))
	fetcher := &blockingFetcher{started: make(chan struct{}), release: make(chan struct{})}
	kernel := testkit.NewFakeEngine()
	kernel.SetNodes(value.ID, engine.NodeInfo{Name: "node-a", Type: "ss"})
	service := NewService(repo, kernel, fetcher, t.TempDir())
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _, _ = service.Refresh(context.Background(), value.ID) }()
	<-fetcher.started
	go func() { defer wg.Done(); _, _ = service.Refresh(context.Background(), value.ID) }()
	time.Sleep(20 * time.Millisecond)
	close(fetcher.release)
	wg.Wait()
	if fetcher.max.Load() != 1 {
		t.Fatalf("overlapping fetches = %d", fetcher.max.Load())
	}
}
