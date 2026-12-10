package subscription

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/kernel/engine"
	"github.com/aceaura/model-surge-proxy/backend/redact"
	"github.com/aceaura/model-surge-proxy/backend/ringlog"
)

type Store interface {
	List(context.Context) ([]Subscription, error)
	Get(context.Context, string) (Subscription, error)
	Create(context.Context, Subscription) (Subscription, error)
	Insert(context.Context, Subscription) (Subscription, error)
	Update(context.Context, Subscription) (Subscription, error)
	Delete(context.Context, string) error
	Refs(context.Context, string) ([]string, error)
	RecordResult(context.Context, string, int, time.Time, error) error
}

type FetchClient interface {
	Fetch(context.Context, string) ([]byte, error)
}

// Service serializes metadata mutations and uses one mutex per subscription to
// prevent overlapping manual and scheduled fetches.
type Service struct {
	repo        Store
	kernel      engine.Engine
	fetcher     FetchClient
	providerDir string

	mu          sync.Mutex
	refreshMu   sync.Mutex
	refreshLock map[string]*sync.Mutex
	afterChange func(context.Context, string) error
}

func NewService(repo Store, kernel engine.Engine, fetcher FetchClient, providerDir string) *Service {
	return &Service{repo: repo, kernel: kernel, fetcher: fetcher, providerDir: providerDir, refreshLock: make(map[string]*sync.Mutex)}
}

// SetAfterChange installs the egress reconciliation callback. It is called
// after subscription creation/deletion and after a new provider snapshot has
// been written and successfully reloaded.
func (s *Service) SetAfterChange(callback func(context.Context, string) error) {
	s.mu.Lock()
	s.afterChange = callback
	s.mu.Unlock()
}

func (s *Service) List(ctx context.Context) ([]View, error) {
	values, err := s.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	views := make([]View, 0, len(values))
	for _, value := range values {
		views = append(views, value.View())
	}
	return views, nil
}

func (s *Service) Get(ctx context.Context, id string) (View, error) {
	value, err := s.repo.Get(ctx, id)
	if err != nil {
		return View{}, err
	}
	return value.View(), nil
}

func (s *Service) Create(ctx context.Context, value Subscription) (View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value.Name = strings.TrimSpace(value.Name)
	value.URL = strings.TrimSpace(value.URL)
	if value.IntervalMinutes == 0 {
		value.IntervalMinutes = 1440
	}
	if err := Validate(value); err != nil {
		return View{}, err
	}
	created, err := s.repo.Create(ctx, value)
	if err != nil {
		return View{}, err
	}
	redact.Register(created.URL)
	// A failed first fetch must not roll back the saved subscription. The
	// provider is added to Desired only after a valid snapshot exists.
	view, refreshErr := s.refreshLocked(ctx, created)
	if refreshErr != nil {
		return view, refreshErr
	}
	return view, nil
}

func (s *Service) Update(ctx context.Context, id string, patch Patch) (View, error) {
	lock := s.lockFor(id)
	lock.Lock()
	defer lock.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, err := s.repo.Get(ctx, id)
	if err != nil {
		return View{}, err
	}
	updated := existing
	updated.Name = strings.TrimSpace(patch.Name)
	updated.AutoUpdate = patch.AutoUpdate
	updated.IntervalMinutes = patch.IntervalMinutes
	if updated.IntervalMinutes == 0 {
		updated.IntervalMinutes = 1440
	}
	if patch.URL != nil {
		updated.URL = strings.TrimSpace(*patch.URL)
	}
	if err := Validate(updated); err != nil {
		return View{}, err
	}
	updated, err = s.repo.Update(ctx, updated)
	if err != nil {
		return View{}, err
	}
	if updated.URL != existing.URL {
		redact.Register(updated.URL)
		redact.Unregister(existing.URL)
		return s.refreshLocked(ctx, updated)
	}
	if err := s.notifyChange(ctx, id); err != nil {
		rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		_, rollbackErr := s.repo.Insert(rollbackCtx, existing)
		cancel()
		if rollbackErr != nil {
			rollbackErr = errors.New("restore subscription update: " + redact.Error(rollbackErr, existing.URL))
			ringlog.Push(ringlog.LevelError, "subscription", redact.Error(rollbackErr, existing.URL))
			return View{}, errors.Join(err, rollbackErr)
		}
		return View{}, err
	}
	return updated.View(), nil
}

func (s *Service) Refresh(ctx context.Context, id string) (View, error) {
	lock := s.lockFor(id)
	lock.Lock()
	defer lock.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	value, err := s.repo.Get(ctx, id)
	if err != nil {
		return View{}, err
	}
	redact.Register(value.URL)
	defer redact.Unregister(value.URL)
	return s.refreshLocked(ctx, value)
}

// refreshLocked expects s.mu and, for public Refresh, the per-subscription lock.
func (s *Service) refreshLocked(ctx context.Context, value Subscription) (View, error) {
	fail := func(cause error) (View, error) {
		if recordErr := s.repo.RecordResult(ctx, value.ID, value.NodeCount, time.Time{}, cause); recordErr != nil {
			return View{}, recordErr
		}
		latest, getErr := s.repo.Get(ctx, value.ID)
		if getErr != nil {
			return View{}, getErr
		}
		return latest.View(), cause
	}
	body, err := s.fetcher.Fetch(ctx, value.URL)
	if err != nil {
		return fail(err)
	}
	proxies, err := Parse(body)
	if err != nil {
		return fail(err)
	}
	path := filepath.Join(s.providerDir, value.ID+".yaml")
	backup, readErr := os.ReadFile(path)
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return fail(fmt.Errorf("back up provider snapshot: %w", readErr))
	}
	hadSnapshot := readErr == nil
	if err := WriteProvider(s.providerDir, value.ID, proxies); err != nil {
		return fail(err)
	}

	rollback := func(cause error) (View, error) {
		if rollbackErr := s.restoreProvider(ctx, value.ID, backup, hadSnapshot); rollbackErr != nil {
			sanitized := errors.New("restore previous provider: " + redact.Error(rollbackErr, value.URL))
			ringlog.Push(ringlog.LevelError, "subscription", redact.Error(sanitized, value.URL))
			cause = errors.Join(cause, sanitized)
		}
		return fail(cause)
	}

	// A newly created subscription is not in the kernel's current provider table
	// yet. Reconciliation adds it; existing providers take the lighter reload path.
	reconciled := false
	if err := s.kernel.ReloadProvider(ctx, value.ID); err != nil {
		if !errors.Is(err, engine.ErrNotFound) {
			return rollback(err)
		}
		if err := s.notifyChange(ctx, value.ID); err != nil {
			return rollback(err)
		}
		reconciled = true
	}
	nodes, err := s.kernel.Nodes(value.ID)
	if err != nil {
		return rollback(err)
	}
	if len(nodes) == 0 {
		return rollback(apperr.New(apperr.InvalidRequest, "subscription contains no nodes"))
	}
	if !reconciled {
		if err := s.notifyChange(ctx, value.ID); err != nil {
			return rollback(err)
		}
	}
	now := time.Now().UTC()
	if err := s.repo.RecordResult(ctx, value.ID, len(proxies), now, nil); err != nil {
		if rollbackErr := s.restoreProvider(ctx, value.ID, backup, hadSnapshot); rollbackErr != nil {
			rollbackErr = errors.New("restore previous provider: " + redact.Error(rollbackErr, value.URL))
			ringlog.Push(ringlog.LevelError, "subscription", redact.Error(rollbackErr, value.URL))
			err = errors.Join(err, rollbackErr)
		}
		return View{}, err
	}
	value.NodeCount = len(proxies)
	value.UpdatedOKAt = &now
	value.LastError = ""
	value.LastErrorAt = nil
	ringlog.Push(ringlog.LevelInfo, "subscription", fmt.Sprintf("refreshed subscription=%s nodes=%d", value.ID, len(proxies)))
	return value.View(), nil
}

// restoreProvider compensates both the on-disk snapshot and all runtime users
// of that snapshot. Compensation must still run when the request that triggered
// the refresh has been canceled.
func (s *Service) restoreProvider(ctx context.Context, id string, backup []byte, hadSnapshot bool) error {
	rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	var restoreErr error
	if hadSnapshot {
		restoreErr = restoreProviderSnapshot(s.providerDir, id, backup)
	} else {
		restoreErr = os.Remove(filepath.Join(s.providerDir, id+".yaml"))
		if errors.Is(restoreErr, os.ErrNotExist) {
			restoreErr = nil
		}
	}

	reloadErr := s.kernel.ReloadProvider(rollbackCtx, id)
	if !hadSnapshot && errors.Is(reloadErr, engine.ErrNotFound) {
		reloadErr = nil
	}
	var reconcileErr error
	if s.afterChange != nil {
		reconcileErr = s.notifyChange(rollbackCtx, id)
		if reconcileErr == nil {
			// A successful full reconciliation has already loaded the restored file,
			// making a redundant provider reload error irrelevant.
			reloadErr = nil
		}
	}
	return errors.Join(restoreErr, reloadErr, reconcileErr)
}

func (s *Service) Delete(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, err := s.repo.Get(ctx, id)
	if err != nil {
		return err
	}
	refs, err := s.repo.Refs(ctx, id)
	if err != nil {
		return err
	}
	if len(refs) != 0 {
		return apperr.WithRefs(apperr.New(apperr.InUse, "subscription is in use: "+strings.Join(refs, ", ")), refs)
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	if err := s.notifyChange(ctx, id); err != nil {
		rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		_, rollbackErr := s.repo.Insert(rollbackCtx, existing)
		cancel()
		if rollbackErr != nil {
			rollbackErr = errors.New("restore deleted subscription: " + redact.Error(rollbackErr, existing.URL))
			ringlog.Push(ringlog.LevelError, "subscription", redact.Error(rollbackErr, existing.URL))
			return errors.Join(err, rollbackErr)
		}
		return err
	}
	redact.Unregister(existing.URL)
	_ = os.Remove(filepath.Join(s.providerDir, id+".yaml"))
	return nil
}

func (s *Service) notifyChange(ctx context.Context, id string) error {
	if s.afterChange != nil {
		return s.afterChange(ctx, id)
	}
	return nil
}

func (s *Service) lockFor(id string) *sync.Mutex {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	lock := s.refreshLock[id]
	if lock == nil {
		lock = &sync.Mutex{}
		s.refreshLock[id] = lock
	}
	return lock
}

// Restore registers existing URLs and fetches only subscriptions whose local
// provider snapshot is missing. Errors are aggregated without exposing URLs.
func (s *Service) Restore(ctx context.Context) error {
	values, err := s.repo.List(ctx)
	if err != nil {
		return err
	}
	var failures []error
	for _, value := range values {
		redact.Register(value.URL)
		_, statErr := os.Stat(filepath.Join(s.providerDir, value.ID+".yaml"))
		if statErr == nil {
			continue
		}
		if !errors.Is(statErr, os.ErrNotExist) {
			failures = append(failures, statErr)
			continue
		}
		if _, err := s.Refresh(ctx, value.ID); err != nil {
			failures = append(failures, errors.New(redact.Error(err, value.URL)))
		}
	}
	if len(failures) != 0 {
		return errors.Join(failures...)
	}
	return nil
}

// RunSync checks once per minute. SyncOnce is exported for deterministic tests.
func (s *Service) RunSync(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if err := s.SyncOnce(ctx, now); err != nil {
				ringlog.Push(ringlog.LevelWarn, "subscription", "scheduled sync: "+redact.Error(err))
			}
		}
	}
}

func (s *Service) SyncOnce(ctx context.Context, now time.Time) error {
	values, err := s.repo.List(ctx)
	if err != nil {
		return err
	}
	var failures []error
	for _, value := range values {
		if !value.AutoUpdate || !due(value, now) {
			continue
		}
		lock := s.lockFor(value.ID)
		lock.Lock()
		s.mu.Lock()
		latest, getErr := s.repo.Get(ctx, value.ID)
		if getErr == nil {
			_, getErr = s.refreshLocked(ctx, latest)
		}
		s.mu.Unlock()
		lock.Unlock()
		if getErr != nil && !errors.Is(getErr, context.Canceled) {
			failures = append(failures, errors.New(redact.Error(getErr, value.URL)))
		}
	}
	return errors.Join(failures...)
}

func due(value Subscription, now time.Time) bool {
	base := value.UpdatedAt
	if base.IsZero() {
		base = value.CreatedAt
	}
	if value.UpdatedOKAt != nil {
		base = *value.UpdatedOKAt
	} else if value.LastErrorAt != nil {
		base = *value.LastErrorAt
	}
	return !base.Add(time.Duration(value.IntervalMinutes) * time.Minute).After(now)
}
