// Package node provides a per-subscription node catalog and a bounded,
// in-memory delay-result cache. No node credentials enter its views.
package node

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/kernel/engine"
	"github.com/aceaura/model-surge-proxy/backend/redact"
)

type DelayResult struct {
	LatencyMS *int   `json:"latency_ms,omitempty"`
	Timeout   bool   `json:"timeout"`
	Error     string `json:"error,omitempty"`
}

type View struct {
	Name      string   `json:"name"`
	Type      string   `json:"type"`
	Alive     bool     `json:"alive"`
	LatencyMS *int     `json:"latency_ms,omitempty"`
	Timeout   bool     `json:"timeout"`
	Added     bool     `json:"added"`
	EgressID  string   `json:"egress_id,omitempty"`
	EgressIDs []string `json:"egress_ids"`
}

type cachedNode struct {
	info   engine.NodeInfo
	result *DelayResult
}

type EgressLookup interface {
	IDsForNode(subscriptionID, nodeName string) []string
}

type Settings interface {
	TestURL(context.Context) (string, error)
}

type Service struct {
	kernel   engine.Engine
	egresses EgressLookup
	settings Settings

	mu    sync.RWMutex
	nodes map[string]map[string]cachedNode
}

func NewService(kernel engine.Engine, egresses EgressLookup, settings Settings) *Service {
	return &Service{kernel: kernel, egresses: egresses, settings: settings, nodes: make(map[string]map[string]cachedNode)}
}

// Refresh replaces the subscription snapshot and drops delay results for nodes
// that disappeared. Results for surviving nodes remain available.
func (s *Service) Refresh(subscriptionID string) error {
	infos, err := s.kernel.Nodes(subscriptionID)
	if err != nil {
		return err
	}
	next := make(map[string]cachedNode, len(infos))
	s.mu.Lock()
	for _, info := range infos {
		entry := cachedNode{info: info}
		if previous, ok := s.nodes[subscriptionID][info.Name]; ok {
			entry.result = cloneResult(previous.result)
		}
		next[info.Name] = entry
	}
	s.nodes[subscriptionID] = next
	s.mu.Unlock()
	return nil
}

func (s *Service) List(ctx context.Context, subscriptionID, query, nodeType string) ([]View, error) {
	s.mu.RLock()
	_, loaded := s.nodes[subscriptionID]
	s.mu.RUnlock()
	if !loaded {
		if err := s.Refresh(subscriptionID); err != nil {
			return nil, catalogError(err)
		}
	}
	query = strings.ToLower(strings.TrimSpace(query))
	nodeType = strings.ToLower(strings.TrimSpace(nodeType))
	s.mu.RLock()
	entries := make([]cachedNode, 0, len(s.nodes[subscriptionID]))
	for _, entry := range s.nodes[subscriptionID] {
		entries = append(entries, cachedNode{info: entry.info, result: cloneResult(entry.result)})
	}
	s.mu.RUnlock()
	// Engine node order is preserved by a second lookup where possible; sorting
	// by name keeps map-backed snapshots deterministic.
	infos, err := s.kernel.Nodes(subscriptionID)
	if err != nil {
		return nil, catalogError(err)
	}
	byName := make(map[string]cachedNode, len(entries))
	for _, entry := range entries {
		byName[entry.info.Name] = entry
	}
	views := make([]View, 0, len(infos))
	for _, info := range infos {
		if query != "" && !strings.Contains(strings.ToLower(info.Name), query) {
			continue
		}
		if nodeType != "" && strings.ToLower(info.Type) != nodeType {
			continue
		}
		entry := byName[info.Name]
		view := View{Name: info.Name, Type: info.Type, Alive: info.Alive, EgressIDs: []string{}}
		if entry.result != nil {
			view.LatencyMS = cloneInt(entry.result.LatencyMS)
			view.Timeout = entry.result.Timeout
		}
		if s.egresses != nil {
			view.EgressIDs = s.egresses.IDsForNode(subscriptionID, info.Name)
			view.Added = len(view.EgressIDs) != 0
			if view.Added {
				view.EgressID = view.EgressIDs[0]
			}
		}
		views = append(views, view)
	}
	return views, nil
}

// Delay probes the requested nodes with at most 16 in flight and a five-second
// timeout per node. An empty names list means all currently known nodes.
func (s *Service) Delay(ctx context.Context, subscriptionID string, names []string) (map[string]DelayResult, error) {
	if err := s.Refresh(subscriptionID); err != nil {
		return nil, catalogError(err)
	}
	testURL := "https://www.gstatic.com/generate_204"
	if s.settings != nil {
		value, err := s.settings.TestURL(ctx)
		if err != nil {
			return nil, err
		}
		testURL = value
	}
	s.mu.RLock()
	known := make(map[string]engine.NodeInfo, len(s.nodes[subscriptionID]))
	for name, entry := range s.nodes[subscriptionID] {
		known[name] = entry.info
	}
	s.mu.RUnlock()
	if len(names) == 0 {
		for name := range known {
			names = append(names, name)
		}
	}
	results := make(map[string]DelayResult, len(names))
	seen := make(map[string]struct{}, len(names))
	sem := make(chan struct{}, 16)
	var wg sync.WaitGroup
	var resultMu sync.Mutex
	for _, name := range names {
		if _, duplicate := seen[name]; duplicate {
			continue
		}
		seen[name] = struct{}{}
		if _, exists := known[name]; !exists {
			resultMu.Lock()
			results[name] = DelayResult{Timeout: true, Error: "node does not exist"}
			resultMu.Unlock()
			continue
		}
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				resultMu.Lock()
				results[name] = DelayResult{Timeout: true, Error: "request canceled"}
				resultMu.Unlock()
				return
			}
			probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			latency, err := s.kernel.Delay(probeCtx, subscriptionID, name, testURL, 5*time.Second)
			cancel()
			result := DelayResult{}
			if err != nil {
				result.Timeout = errors.Is(err, context.DeadlineExceeded)
				var networkError net.Error
				if errors.As(err, &networkError) && networkError.Timeout() {
					result.Timeout = true
				}
				result.Error = redact.Error(err)
			} else {
				result.LatencyMS = &latency
			}
			resultMu.Lock()
			results[name] = result
			copy := cloneResult(&result)
			s.mu.Lock()
			if entry, stillExists := s.nodes[subscriptionID][name]; stillExists {
				entry.result = copy
				s.nodes[subscriptionID][name] = entry
			}
			s.mu.Unlock()
			resultMu.Unlock()
		}(name)
	}
	wg.Wait()
	return results, nil
}

func catalogError(err error) error {
	if errors.Is(err, engine.ErrNotFound) {
		return apperr.New(apperr.NotFound, "subscription not found")
	}
	return apperr.New(apperr.KernelUnavailable, redact.Error(err))
}

func cloneResult(result *DelayResult) *DelayResult {
	if result == nil {
		return nil
	}
	copy := *result
	copy.LatencyMS = cloneInt(result.LatencyMS)
	return &copy
}

func cloneInt(value *int) *int {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
