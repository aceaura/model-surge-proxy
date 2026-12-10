package testkit

import (
	"context"
	"sync"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/kernel/engine"
)

// FakeEngine is a concurrency-safe engine test double. Its hooks allow tests
// to inject protocol errors without importing the fused kernel internals.
type FakeEngine struct {
	mu                  sync.Mutex
	Desired             []engine.Desired
	Selections          [][2]string
	Reloads             []string
	NodesBySubscription map[string][]engine.NodeInfo
	StatusValue         engine.Status
	ApplyErr            error
	SelectErr           error
	NodesErr            error
	ReloadErr           error
	CloseErr            error
	DelayFunc           func(context.Context, string, string, string, time.Duration) (int, error)
	ApplyFunc           func(context.Context, engine.Desired) error
	Closed              bool
}

func NewFakeEngine() *FakeEngine {
	return &FakeEngine{NodesBySubscription: make(map[string][]engine.NodeInfo), StatusValue: engine.Status{State: engine.StateReady, Version: "test"}}
}

func (f *FakeEngine) Apply(ctx context.Context, desired engine.Desired) error {
	f.mu.Lock()
	hook := f.ApplyFunc
	applyErr := f.ApplyErr
	f.mu.Unlock()
	if hook != nil {
		if err := hook(ctx, desired); err != nil {
			return err
		}
	}
	if applyErr != nil {
		return applyErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Desired = append(f.Desired, desired)
	f.StatusValue.EgressCount = len(desired.Egresses)
	f.StatusValue.ListeningCount = 0
	for _, egress := range desired.Egresses {
		if egress.Enabled {
			f.StatusValue.ListeningCount++
		}
	}
	if f.StatusValue.ListeningCount == 0 {
		f.StatusValue.State = engine.StateDisabled
	} else {
		f.StatusValue.State = engine.StateReady
	}
	return nil
}

func (f *FakeEngine) Select(egressID, node string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.SelectErr != nil {
		return f.SelectErr
	}
	f.Selections = append(f.Selections, [2]string{egressID, node})
	return nil
}

func (f *FakeEngine) Nodes(subscriptionID string) ([]engine.NodeInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.NodesErr != nil {
		return nil, f.NodesErr
	}
	return append([]engine.NodeInfo(nil), f.NodesBySubscription[subscriptionID]...), nil
}

func (f *FakeEngine) Delay(ctx context.Context, subID, node, url string, timeout time.Duration) (int, error) {
	f.mu.Lock()
	hook := f.DelayFunc
	f.mu.Unlock()
	if hook != nil {
		return hook(ctx, subID, node, url, timeout)
	}
	return 25, nil
}

func (f *FakeEngine) ReloadProvider(_ context.Context, subID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ReloadErr != nil {
		return f.ReloadErr
	}
	f.Reloads = append(f.Reloads, subID)
	return nil
}

func (f *FakeEngine) Status() engine.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.StatusValue
}

func (f *FakeEngine) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Closed = true
	return f.CloseErr
}

func (f *FakeEngine) SetNodes(subscriptionID string, nodes ...engine.NodeInfo) {
	f.mu.Lock()
	f.NodesBySubscription[subscriptionID] = append([]engine.NodeInfo(nil), nodes...)
	f.mu.Unlock()
}
