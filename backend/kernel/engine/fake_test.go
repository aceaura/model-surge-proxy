package engine

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestFakeEngineRecordsCopiesAndInjectsResults(t *testing.T) {
	fake := NewFakeEngine()
	desired := Desired{
		Subscriptions: []Subscription{{ID: "sub-a"}},
		Egresses:      []Egress{{ID: "egr-a", Enabled: true}, {ID: "egr-off", Enabled: false}},
	}
	if err := fake.Apply(context.Background(), desired); err != nil {
		t.Fatal(err)
	}
	desired.Subscriptions[0].ID = "mutated"
	desired.Egresses[0].ID = "mutated"
	if status := fake.Status(); status.State != StateReady || status.EgressCount != 1 || status.ListeningCount != 1 || status.StartedAt == nil {
		t.Fatalf("ready status = %#v", status)
	}

	fake.NodesResult = []NodeInfo{{Name: "node-a", Type: "socks5"}}
	fake.DelayResult = 123
	if err := fake.Select("egr-a", "node-a"); err != nil {
		t.Fatal(err)
	}
	nodes, err := fake.Nodes("sub-a")
	if err != nil || len(nodes) != 1 || nodes[0].Name != "node-a" {
		t.Fatalf("Nodes = %#v, %v", nodes, err)
	}
	nodes[0].Name = "mutated"
	delay, err := fake.Delay(context.Background(), "sub-a", "node-a", "https://example.test/", 2*time.Second)
	if err != nil || delay != 123 {
		t.Fatalf("Delay = %d, %v", delay, err)
	}
	if err := fake.ReloadProvider(context.Background(), "sub-a"); err != nil {
		t.Fatal(err)
	}
	calls := fake.Calls()
	calls[0].Desired.Egresses[0].ID = "also-mutated"
	calls = fake.Calls()
	if got := calls[0].Desired; got.Subscriptions[0].ID != "sub-a" || got.Egresses[0].ID != "egr-a" {
		t.Fatalf("recorded desired was not deep copied: %#v", got)
	}
	wantMethods := []string{"Apply", "Select", "Nodes", "Delay", "ReloadProvider"}
	for i, want := range wantMethods {
		if calls[i].Method != want {
			t.Fatalf("call %d = %q, want %q", i, calls[i].Method, want)
		}
	}
	if calls[3].Timeout != 2*time.Second || calls[3].URL != "https://example.test/" {
		t.Fatalf("delay call = %#v", calls[3])
	}
	freshNodes, _ := fake.Nodes("sub-a")
	if freshNodes[0].Name != "node-a" {
		t.Fatalf("Nodes result was aliased: %#v", freshNodes)
	}

	started := *fake.Status().StartedAt
	injected := Status{State: StateError, LastError: "injected", StartedAt: &started}
	fake.SetStatus(injected)
	status := fake.Status()
	*status.StartedAt = time.Time{}
	if fake.Status().StartedAt.Equal(time.Time{}) {
		t.Fatal("Status StartedAt was aliased")
	}

	fake.ResetCalls()
	if len(fake.Calls()) != 0 {
		t.Fatal("ResetCalls retained calls")
	}
	if err := fake.Close(); err != nil || !fake.Closed() || fake.Status().State != StateDisabled {
		t.Fatalf("Close: err=%v closed=%v status=%#v", err, fake.Closed(), fake.Status())
	}
}

func TestFakeEngineMethodErrors(t *testing.T) {
	fake := NewFakeEngine()
	injected := errors.New("injected")
	fake.ApplyErr = injected
	fake.SelectErr = injected
	fake.NodesErr = injected
	fake.DelayErr = injected
	fake.ReloadProviderErr = injected
	fake.CloseErr = injected
	if err := fake.Apply(context.Background(), Desired{}); !errors.Is(err, injected) {
		t.Fatalf("Apply error = %v", err)
	}
	if err := fake.Select("e", "n"); !errors.Is(err, injected) {
		t.Fatalf("Select error = %v", err)
	}
	if _, err := fake.Nodes("s"); !errors.Is(err, injected) {
		t.Fatalf("Nodes error = %v", err)
	}
	if _, err := fake.Delay(context.Background(), "s", "n", "https://example.test", time.Second); !errors.Is(err, injected) {
		t.Fatalf("Delay error = %v", err)
	}
	if err := fake.ReloadProvider(context.Background(), "s"); !errors.Is(err, injected) {
		t.Fatalf("ReloadProvider error = %v", err)
	}
	if err := fake.Close(); !errors.Is(err, injected) {
		t.Fatalf("Close error = %v", err)
	}
	if got := len(fake.Calls()); got != 6 {
		t.Fatalf("recorded calls = %d, want 6", got)
	}
	if reflect.DeepEqual(fake.Calls(), []FakeCall{}) {
		t.Fatal("calls unexpectedly empty")
	}
}
