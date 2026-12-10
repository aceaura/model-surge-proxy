package node

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/internal/testkit"
	"github.com/aceaura/model-surge-proxy/backend/kernel/engine"
)

type egressLookupFunc func(string, string) []string

func (f egressLookupFunc) IDsForNode(subscriptionID, name string) []string {
	return f(subscriptionID, name)
}

type staticSettings struct {
	url string
	err error
}

func (s staticSettings) TestURL(context.Context) (string, error) { return s.url, s.err }

func TestListFilterCacheAndEgressMapping(t *testing.T) {
	kernel := testkit.NewFakeEngine()
	kernel.SetNodes("sub", engine.NodeInfo{Name: "Alpha", Type: "SS", Alive: true}, engine.NodeInfo{Name: "Beta", Type: "VMess"})
	kernel.DelayFunc = func(_ context.Context, _, node, target string, _ time.Duration) (int, error) {
		if target != "http://test.local/204" {
			return 0, fmt.Errorf("wrong test URL %s", target)
		}
		if node == "Beta" {
			return 0, errors.New("dial failed")
		}
		return 42, nil
	}
	lookup := egressLookupFunc(func(_ string, name string) []string {
		if name == "Alpha" {
			return []string{"egr_1", "egr_2"}
		}
		return []string{}
	})
	service := NewService(kernel, lookup, staticSettings{url: "http://test.local/204"})
	results, err := service.Delay(context.Background(), "sub", nil)
	if err != nil || results["Alpha"].LatencyMS == nil || *results["Alpha"].LatencyMS != 42 || results["Beta"].Error != "dial failed" {
		t.Fatalf("delay results = %#v, %v", results, err)
	}
	views, err := service.List(context.Background(), "sub", "alp", "ss")
	if err != nil || len(views) != 1 || !views[0].Added || views[0].EgressID != "egr_1" || len(views[0].EgressIDs) != 2 || views[0].LatencyMS == nil {
		t.Fatalf("filtered views = %#v, %v", views, err)
	}

	kernel.SetNodes("sub", engine.NodeInfo{Name: "Alpha", Type: "SS", Alive: false}, engine.NodeInfo{Name: "Gamma", Type: "Trojan"})
	if err := service.Refresh("sub"); err != nil {
		t.Fatal(err)
	}
	views, err = service.List(context.Background(), "sub", "", "")
	if err != nil || len(views) != 2 {
		t.Fatalf("refreshed views = %#v, %v", views, err)
	}
	for _, view := range views {
		if view.Name == "Beta" {
			t.Fatal("disappeared node remained in cache")
		}
		if view.Name == "Gamma" && view.LatencyMS != nil {
			t.Fatal("new node inherited delay result")
		}
	}
}

func TestUnknownSubscriptionMapsToNotFound(t *testing.T) {
	kernel := testkit.NewFakeEngine()
	kernel.NodesErr = engine.ErrNotFound
	service := NewService(kernel, nil, nil)
	if _, err := service.List(context.Background(), "missing", "", ""); apperr.CodeOf(err) != apperr.NotFound {
		t.Fatalf("List unknown subscription error = %v", err)
	}
	if _, err := service.Delay(context.Background(), "missing", nil); apperr.CodeOf(err) != apperr.NotFound {
		t.Fatalf("Delay unknown subscription error = %v", err)
	}
}

func TestDelayConcurrencyLimitUnknownAndCancellation(t *testing.T) {
	kernel := testkit.NewFakeEngine()
	nodes := make([]engine.NodeInfo, 40)
	for index := range nodes {
		nodes[index] = engine.NodeInfo{Name: fmt.Sprintf("node-%02d", index), Type: "ss"}
	}
	kernel.SetNodes("sub", nodes...)
	var active, maximum atomic.Int32
	kernel.DelayFunc = func(ctx context.Context, _, _, _ string, _ time.Duration) (int, error) {
		current := active.Add(1)
		defer active.Add(-1)
		for {
			previous := maximum.Load()
			if current <= previous || maximum.CompareAndSwap(previous, current) {
				break
			}
		}
		select {
		case <-time.After(10 * time.Millisecond):
			return 10, nil
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	service := NewService(kernel, nil, nil)
	results, err := service.Delay(context.Background(), "sub", nil)
	if err != nil || len(results) != 40 || maximum.Load() > 16 || maximum.Load() < 2 {
		t.Fatalf("concurrent delay: results=%d max=%d err=%v", len(results), maximum.Load(), err)
	}
	results, err = service.Delay(context.Background(), "sub", []string{"missing", "missing"})
	if err != nil || len(results) != 1 || !results["missing"].Timeout {
		t.Fatalf("unknown node result = %#v, %v", results, err)
	}

	kernel.DelayFunc = func(ctx context.Context, _, _, _ string, _ time.Duration) (int, error) {
		<-ctx.Done()
		return 0, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	results, err = service.Delay(ctx, "sub", []string{"node-00"})
	if err != nil || !results["node-00"].Timeout {
		t.Fatalf("deadline result = %#v, %v", results, err)
	}
}
