package store_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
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

	subscriptions := subscription.NewRepo(pool)
	sub, err := subscriptions.Create(ctx, subscription.Subscription{ID: "sub_integration", Name: "integration", URL: "https://example.com/feed", AutoUpdate: true, IntervalMinutes: 60})
	if err != nil {
		t.Fatal(err)
	}
	duplicate := sub
	duplicate.ID = "sub_duplicate"
	if _, err := subscriptions.Create(ctx, duplicate); apperr.CodeOf(err) != apperr.AlreadyExists {
		t.Fatalf("duplicate subscription error = %v", err)
	}

	egresses := egress.NewRepo(pool)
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

	settingsRepo := settings.NewRepo(pool)
	if err := settingsRepo.Put(ctx, settings.Settings{AdvertiseHost: "proxy.example.com", TestURL: "http://test.local/204"}); err != nil {
		t.Fatal(err)
	}
	configured, err := settingsRepo.Get(ctx)
	if err != nil || configured.AdvertiseHost != "proxy.example.com" {
		t.Fatalf("settings round trip = %+v, %v", configured, err)
	}
}
