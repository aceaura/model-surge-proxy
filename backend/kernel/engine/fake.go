package engine

import (
	"context"
	"sync"
	"time"
)

// FakeCall records one Engine invocation. Applied Desired values and all other
// arguments are copied so a test can safely retain and inspect them.
type FakeCall struct {
	Method         string
	Desired        Desired
	EgressID       string
	SubscriptionID string
	Node           string
	URL            string
	Timeout        time.Duration
}

// FakeEngine is a concurrency-safe, exported test double for server packages.
// Zero-value use is supported. Method-specific errors take precedence over
// results. Calls returns an independent snapshot in invocation order.
type FakeEngine struct {
	mu     sync.Mutex
	calls  []FakeCall
	status Status
	closed bool

	ApplyErr          error
	SelectErr         error
	NodesErr          error
	DelayErr          error
	ReloadProviderErr error
	CloseErr          error

	NodesResult []NodeInfo
	DelayResult int
}

func NewFakeEngine() *FakeEngine {
	return &FakeEngine{status: Status{State: StateDisabled, Version: "fake"}}
}

func (f *FakeEngine) Apply(_ context.Context, desired Desired) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, FakeCall{Method: "Apply", Desired: cloneDesired(desired)})
	if f.ApplyErr != nil {
		return f.ApplyErr
	}
	enabled := 0
	for _, egress := range desired.Egresses {
		if egress.Enabled {
			enabled++
		}
	}
	f.status.State = StateReady
	f.status.EgressCount = enabled
	f.status.ListeningCount = enabled
	f.status.LastError = ""
	if enabled == 0 {
		f.status.State = StateDisabled
		f.status.ListeningCount = 0
		f.status.StartedAt = nil
	} else if f.status.StartedAt == nil {
		now := time.Now().UTC()
		f.status.StartedAt = &now
	}
	return nil
}

func (f *FakeEngine) Select(egressID, node string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, FakeCall{Method: "Select", EgressID: egressID, Node: node})
	return f.SelectErr
}

func (f *FakeEngine) Nodes(subID string) ([]NodeInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, FakeCall{Method: "Nodes", SubscriptionID: subID})
	if f.NodesErr != nil {
		return nil, f.NodesErr
	}
	return append([]NodeInfo(nil), f.NodesResult...), nil
}

func (f *FakeEngine) Delay(_ context.Context, subID, node, testURL string, timeout time.Duration) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, FakeCall{Method: "Delay", SubscriptionID: subID, Node: node, URL: testURL, Timeout: timeout})
	if f.DelayErr != nil {
		return 0, f.DelayErr
	}
	return f.DelayResult, nil
}

func (f *FakeEngine) ReloadProvider(_ context.Context, subID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, FakeCall{Method: "ReloadProvider", SubscriptionID: subID})
	return f.ReloadProviderErr
}

func (f *FakeEngine) Status() Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.status.State == "" {
		f.status.State = StateDisabled
	}
	status := f.status
	if status.StartedAt != nil {
		started := *status.StartedAt
		status.StartedAt = &started
	}
	return status
}

// SetStatus injects a status snapshot for service-layer state matrix tests.
func (f *FakeEngine) SetStatus(status Status) {
	f.mu.Lock()
	f.status = status
	f.mu.Unlock()
}

func (f *FakeEngine) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, FakeCall{Method: "Close"})
	f.closed = true
	f.status.State = StateDisabled
	f.status.ListeningCount = 0
	f.status.StartedAt = nil
	return f.CloseErr
}

func (f *FakeEngine) Closed() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

func (f *FakeEngine) Calls() []FakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	calls := make([]FakeCall, len(f.calls))
	for i, call := range f.calls {
		call.Desired = cloneDesired(call.Desired)
		calls[i] = call
	}
	return calls
}

func (f *FakeEngine) ResetCalls() {
	f.mu.Lock()
	f.calls = nil
	f.mu.Unlock()
}

var _ Engine = (*FakeEngine)(nil)
