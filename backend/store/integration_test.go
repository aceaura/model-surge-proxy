package store_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/cache"
	"github.com/aceaura/model-surge-proxy/backend/egress"
	"github.com/aceaura/model-surge-proxy/backend/internal/testkit"
	"github.com/aceaura/model-surge-proxy/backend/settings"
	"github.com/aceaura/model-surge-proxy/backend/store"
	"github.com/aceaura/model-surge-proxy/backend/subscription"
)

func TestPostgreSQLRepositoriesAndConcurrentPortAllocation(t *testing.T) {
	pool := testkit.PostgresPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := store.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx, pool); err != nil {
		t.Fatalf("schema migration is not idempotent: %v", err)
	}

	subscriptions := subscription.NewRepo(pool, nil)
	sub, err := subscriptions.Create(ctx, subscription.Subscription{ID: "sub_integration", Name: "integration", URL: "https://example.com/feed", AutoUpdate: true, IntervalMinutes: 60})
	if err != nil {
		t.Fatal(err)
	}
	duplicate := sub
	duplicate.ID = "sub_duplicate"
	if _, err := subscriptions.Create(ctx, duplicate); apperr.CodeOf(err) != apperr.AlreadyExists {
		t.Fatalf("duplicate subscription error = %v", err)
	}

	egresses := egress.NewRepo(pool, nil)
	const count = 20
	ports := make(chan int, count)
	errors := make(chan error, count)
	ids := make(chan string, count)
	var wg sync.WaitGroup
	for index := 0; index < count; index++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			created, err := egresses.Create(ctx, egress.Egress{
				ID: fmt.Sprintf("egr_integration_%02d", index), Name: fmt.Sprintf("egress-%02d", index),
				SubscriptionID: sub.ID, NodeName: "node-a", Username: "user-name", Password: "password-secret", Enabled: true,
			}, 18000, 18000+count-1)
			if err != nil {
				errors <- err
				return
			}
			ports <- created.ListenPort
			ids <- created.ID
		}(index)
	}
	wg.Wait()
	close(ports)
	close(errors)
	close(ids)
	for err := range errors {
		t.Errorf("concurrent create: %v", err)
	}
	seen := make(map[int]bool)
	for port := range ports {
		if seen[port] {
			t.Errorf("duplicate allocated port %d", port)
		}
		seen[port] = true
	}
	if len(seen) != count {
		t.Fatalf("allocated %d unique ports, want %d", len(seen), count)
	}
	if err := subscriptions.Delete(ctx, sub.ID); apperr.CodeOf(err) != apperr.InUse {
		t.Fatalf("foreign-key delete error = %v", err)
	}
	refs, err := subscriptions.Refs(ctx, sub.ID)
	if err != nil || len(refs) != count {
		t.Fatalf("subscription refs = %d, %v", len(refs), err)
	}

	var firstID string
	for id := range ids {
		firstID = id
		break
	}
	created, err := egresses.Get(ctx, firstID)
	if err != nil {
		t.Fatal(err)
	}
	if err := egresses.Delete(ctx, firstID); err != nil {
		t.Fatal(err)
	}
	reused, err := egresses.Create(ctx, egress.Egress{Name: "port-reuse", SubscriptionID: sub.ID, NodeName: "node-a", Username: "user-name", Password: "password-secret"}, 18000, 18000+count-1)
	if err != nil || reused.ListenPort != created.ListenPort {
		t.Fatalf("port reuse = %+v, want port %d, err=%v", reused, created.ListenPort, err)
	}
	result := egress.TestResult{At: time.Now().UTC(), HTTP: egress.ProbeResult{Error: "password-secret failed"}}
	if err := egresses.SaveTest(ctx, reused.ID, result); err != nil {
		t.Fatal(err)
	}
	saved, err := egresses.Get(ctx, reused.ID)
	if err != nil || saved.LastTest == nil || strings.Contains(saved.LastTest.HTTP.Error, "password-secret") {
		t.Fatalf("saved test was not redacted: %+v, %v", saved.LastTest, err)
	}
	candidate := saved
	candidate.Username = "rollback-candidate"
	if _, err := egresses.Update(ctx, candidate); err != nil {
		t.Fatal(err)
	}
	if _, err := egresses.Insert(ctx, saved); err != nil {
		t.Fatalf("restore exact egress row: %v", err)
	}
	restored, err := egresses.Get(ctx, saved.ID)
	if err != nil || restored.Username != saved.Username || !restored.UpdatedAt.Equal(saved.UpdatedAt) {
		t.Fatalf("exact egress restore = %+v, original=%+v, err=%v", restored, saved, err)
	}
	if err := egresses.Delete(ctx, reused.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := egresses.Create(ctx, egress.Egress{Name: "egress-00", SubscriptionID: sub.ID, NodeName: "node-a", Username: "user-name", Password: "password-secret"}, 18000, 18000+count-1); apperr.CodeOf(err) != apperr.AlreadyExists {
		t.Fatalf("duplicate egress name error = %v", err)
	}

	settingsRepo := settings.NewRepo(pool, nil)
	if err := settingsRepo.Put(ctx, settings.Settings{AdvertiseHost: "proxy.example.com", TestURL: "http://test.local/204"}); err != nil {
		t.Fatal(err)
	}
	configured, err := settingsRepo.Get(ctx)
	if err != nil || configured.AdvertiseHost != "proxy.example.com" {
		t.Fatalf("settings round trip = %+v, %v", configured, err)
	}
}

func TestRedisCachedRepositories(t *testing.T) {
	addr := strings.TrimSpace(os.Getenv("MSP_TEST_REDIS_ADDR"))
	if addr == "" {
		t.Skip("MSP_TEST_REDIS_ADDR is not set; skipping Redis integration test")
	}
	pool := testkit.PostgresPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := store.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	backend := cache.NewRedisDB(addr, 15)
	cacheStore := cache.New(backend, time.Minute)
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	subscriptionID := "sub_cache_" + suffix
	egressID := "egr_cache_" + suffix
	keys := []string{cache.SubscriptionKey(subscriptionID), cache.EgressKey(egressID), cache.SettingsKey()}
	t.Cleanup(func() {
		for _, key := range keys {
			_ = backend.Del(context.Background(), key)
		}
	})

	subscriptions := subscription.NewRepo(pool, cacheStore)
	if _, err := subscriptions.Create(ctx, subscription.Subscription{
		ID: subscriptionID, Name: "cache-" + suffix, URL: "https://example.com/feed", AutoUpdate: true, IntervalMinutes: 60,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := backend.Get(ctx, cache.SubscriptionKey(subscriptionID)); err != nil {
		t.Fatalf("subscription was not written to Redis: %v", err)
	}
	if err := subscriptions.RecordResult(ctx, subscriptionID, 3, time.Now().UTC(), nil); err != nil {
		t.Fatal(err)
	}
	updatedSubscription, err := subscriptions.Get(ctx, subscriptionID)
	if err != nil || updatedSubscription.NodeCount != 3 {
		t.Fatalf("cached subscription refresh = %+v, %v", updatedSubscription, err)
	}

	egresses := egress.NewRepo(pool, cacheStore)
	created, err := egresses.Create(ctx, egress.Egress{
		ID: egressID, Name: "cache-" + suffix, SubscriptionID: subscriptionID, NodeName: "node-a",
		Username: "user-name", Password: "password-secret", Enabled: true,
	}, 18000, 18010)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := backend.Get(ctx, cache.EgressKey(egressID)); err != nil {
		t.Fatalf("egress was not written to Redis: %v", err)
	}
	if _, err := egresses.Get(ctx, egressID); err != nil {
		t.Fatal(err)
	}
	previous, assigned, err := egresses.ReassignPorts(ctx, 18100, 18110)
	if err != nil || assigned[egressID] != 18100 {
		t.Fatalf("reassign cached egress = %+v, %v", assigned, err)
	}
	moved, err := egresses.Get(ctx, egressID)
	if err != nil || moved.ListenPort != 18100 {
		t.Fatalf("cached port after reassignment = %+v, %v", moved, err)
	}
	if err := egresses.RestorePorts(ctx, previous); err != nil {
		t.Fatal(err)
	}
	restored, err := egresses.Get(ctx, egressID)
	if err != nil || restored.ListenPort != created.ListenPort {
		t.Fatalf("cached port after restore = %+v, want %d, %v", restored, created.ListenPort, err)
	}
	if err := egresses.SaveTest(ctx, egressID, egress.TestResult{At: time.Now().UTC(), HTTP: egress.ProbeResult{OK: true}}); err != nil {
		t.Fatal(err)
	}
	tested, err := egresses.Get(ctx, egressID)
	if err != nil || tested.LastTest == nil || !tested.LastTest.HTTP.OK {
		t.Fatalf("cached test result = %+v, %v", tested.LastTest, err)
	}

	settingsRepo := settings.NewRepo(pool, cacheStore)
	if err := settingsRepo.Put(ctx, settings.Settings{AdvertiseHost: "first.example.com", TestURL: "http://test.local/204"}); err != nil {
		t.Fatal(err)
	}
	if err := settingsRepo.Put(ctx, settings.Settings{AdvertiseHost: "second.example.com", TestURL: "http://test.local/204"}); err != nil {
		t.Fatal(err)
	}
	configured, err := settingsRepo.Get(ctx)
	if err != nil || configured.AdvertiseHost != "second.example.com" {
		t.Fatalf("cached settings update = %+v, %v", configured, err)
	}

	if err := egresses.Delete(ctx, egressID); err != nil {
		t.Fatal(err)
	}
	if err := subscriptions.Delete(ctx, subscriptionID); err != nil {
		t.Fatal(err)
	}
	for _, key := range keys[:2] {
		if _, err := backend.Get(ctx, key); err == nil {
			t.Fatalf("deleted repository row remains cached at %s", key)
		}
	}
}
