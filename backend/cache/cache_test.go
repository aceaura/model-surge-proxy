package cache

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type row struct {
	Name  string `json:"name"`
	Value int    `json:"value"`
}

type stub struct {
	mu       sync.Mutex
	data     map[string][]byte
	failGet  bool
	failSet  bool
	notReady bool
	sets     int
	dels     int
}

func newStub() *stub { return &stub{data: map[string][]byte{}} }

func (s *stub) Get(_ context.Context, key string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failGet {
		return nil, errors.New("redis down")
	}
	value, ok := s.data[key]
	if !ok {
		return nil, errors.New("nil")
	}
	return value, nil
}

func (s *stub) Set(_ context.Context, key string, value []byte, _ time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sets++
	if s.failSet {
		return errors.New("redis down")
	}
	s.data[key] = value
	return nil
}

func (s *stub) Del(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dels++
	delete(s.data, key)
	return nil
}

func (s *stub) Ready(context.Context) bool { return !s.notReady }

func (s *stub) has(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.data[key]
	return ok
}

func TestReadThroughBackfills(t *testing.T) {
	backend := newStub()
	cache := New(backend, time.Minute)
	loads := 0
	load := func() (row, error) {
		loads++
		return row{Name: "fresh", Value: 7}, nil
	}
	for range 2 {
		got, err := ReadThrough(context.Background(), cache, "key", load)
		if err != nil || got.Name != "fresh" || got.Value != 7 {
			t.Fatalf("ReadThrough() = %+v, %v", got, err)
		}
	}
	if loads != 1 || !backend.has("key") {
		t.Fatalf("loads = %d, cached = %v", loads, backend.has("key"))
	}
}

func TestReadThroughFailuresFallBack(t *testing.T) {
	for _, test := range []struct {
		name string
		stub *stub
		raw  string
		dels bool
	}{
		{name: "get", stub: &stub{data: map[string][]byte{}, failGet: true}},
		{name: "set", stub: &stub{data: map[string][]byte{}, failSet: true}, dels: true},
		{name: "incompatible", stub: &stub{data: map[string][]byte{"key": []byte(`["stale"]`)}}, dels: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := ReadThrough(context.Background(), New(test.stub, time.Minute), "key", func() (row, error) {
				return row{Name: "fresh"}, nil
			})
			if err != nil || got.Name != "fresh" {
				t.Fatalf("ReadThrough() = %+v, %v", got, err)
			}
			if test.dels && test.stub.dels == 0 {
				t.Fatal("expected invalidation")
			}
		})
	}
}

func TestReadThroughPropagatesLoadError(t *testing.T) {
	want := errors.New("not found")
	_, err := ReadThrough(context.Background(), New(newStub(), time.Minute), "key", func() (row, error) {
		return row{}, want
	})
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
}

func TestWriteThrough(t *testing.T) {
	backend := newStub()
	cache := New(backend, time.Minute)
	if err := WriteThrough(context.Background(), cache, "key", row{Name: "fresh"}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if !backend.has("key") {
		t.Fatal("successful persistence should populate cache")
	}

	want := errors.New("postgres down")
	sets := backend.sets
	if err := WriteThrough(context.Background(), cache, "key", row{}, func() error { return want }); !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
	if backend.sets != sets {
		t.Fatal("failed persistence must not update cache")
	}
}

func TestWriteThroughSetFailureInvalidates(t *testing.T) {
	backend := newStub()
	backend.data["key"] = []byte(`{"name":"stale"}`)
	backend.failSet = true
	if err := WriteThrough(context.Background(), New(backend, time.Minute), "key", row{Name: "fresh"}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if backend.has("key") || backend.dels == 0 {
		t.Fatal("failed cache write should invalidate stale value")
	}
}

func TestDisabledCache(t *testing.T) {
	cache := New(nil, time.Minute)
	loads := 0
	for range 2 {
		if _, err := ReadThrough(context.Background(), cache, "key", func() (row, error) {
			loads++
			return row{}, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if loads != 2 || cache.Ready(context.Background()) {
		t.Fatalf("loads = %d, ready = %v", loads, cache.Ready(context.Background()))
	}
	if err := WriteThrough(context.Background(), cache, "key", row{}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
}

func TestKeysUseProxyNamespace(t *testing.T) {
	if SubscriptionKey("sub") != "msp:subscription:sub" || EgressKey("egr") != "msp:egress:egr" || SettingsKey() != "msp:settings:service" {
		t.Fatal("unexpected proxy cache keys")
	}
}
