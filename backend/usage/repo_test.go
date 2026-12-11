package usage

import (
	"context"
	"testing"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/internal/testkit"
	"github.com/aceaura/model-surge-proxy/backend/kernel/tunnel/statistic"
	"github.com/aceaura/model-surge-proxy/backend/store"
)

func setupRepo(t *testing.T) (*Repo, context.Context) {
	t.Helper()
	pool := testkit.PostgresPool(t)
	ctx := context.Background()
	if err := store.Migrate(ctx, pool); err != nil {
		t.Fatalf("apply schema: %v", err)
	}
	return NewRepo(pool), ctx
}

func TestRecordDeltasUpsertsAndSummarizes(t *testing.T) {
	repo, ctx := setupRepo(t)

	if err := repo.RecordDeltas(ctx, map[string]statistic.EgressUsageDelta{
		"egr_a": {Upload: 100, Download: 200, Connections: 2},
	}); err != nil {
		t.Fatalf("record first delta: %v", err)
	}
	if err := repo.RecordDeltas(ctx, map[string]statistic.EgressUsageDelta{
		"egr_a": {Upload: 50, Download: 25, Connections: 1},
		"egr_b": {Upload: 7, Download: 9, Connections: 1},
	}); err != nil {
		t.Fatalf("record second delta: %v", err)
	}

	summary, err := repo.Summary(ctx, Filter{})
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	if summary.UploadBytes != 157 || summary.DownloadBytes != 234 || summary.Connections != 4 {
		t.Fatalf("unexpected totals: %#v", summary)
	}
	if summary.TotalBytes != 391 || summary.ActiveEgresses != 2 {
		t.Fatalf("unexpected derived totals: %#v", summary)
	}

	only, err := repo.Summary(ctx, Filter{Egress: "egr_a"})
	if err != nil {
		t.Fatalf("filtered summary: %v", err)
	}
	if only.UploadBytes != 150 || only.DownloadBytes != 225 || only.ActiveEgresses != 1 {
		t.Fatalf("unexpected filtered totals: %#v", only)
	}
}

func TestTrendZeroFillsAndRollsUp(t *testing.T) {
	repo, ctx := setupRepo(t)
	base := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	seed := func(egress string, at time.Time, up, down, conns int64) {
		t.Helper()
		if _, err := repo.pool.Exec(ctx, `INSERT INTO egress_usage_buckets
			(egress_id,bucket_start,upload_bytes,download_bytes,connections) VALUES ($1,$2,$3,$4,$5)`,
			egress, at, up, down, conns); err != nil {
			t.Fatalf("seed bucket: %v", err)
		}
	}
	seed("egr_a", base.Add(10*time.Minute), 100, 1000, 1)
	seed("egr_a", base.Add(50*time.Minute), 50, 500, 1)
	seed("egr_a", base.Add(2*time.Hour), 25, 250, 1)

	buckets, err := repo.Trend(ctx, Filter{Start: base, End: base.Add(3 * time.Hour)}, "hour")
	if err != nil {
		t.Fatalf("trend: %v", err)
	}
	if len(buckets) != 3 {
		t.Fatalf("expected 3 zero-filled buckets, got %#v", buckets)
	}
	if buckets[0].UploadBytes != 150 || buckets[0].DownloadBytes != 1500 || buckets[0].Connections != 2 {
		t.Fatalf("first hour must merge minute buckets: %#v", buckets[0])
	}
	if buckets[1].UploadBytes != 0 || buckets[1].Bucket != base.Add(time.Hour) {
		t.Fatalf("second hour must be a zero fill: %#v", buckets[1])
	}
	if buckets[2].UploadBytes != 25 || buckets[2].DownloadBytes != 250 {
		t.Fatalf("third hour mismatch: %#v", buckets[2])
	}

	days, err := repo.Trend(ctx, Filter{Start: base, End: base.Add(24 * time.Hour)}, "day")
	if err != nil {
		t.Fatalf("day trend: %v", err)
	}
	if len(days) != 1 || days[0].UploadBytes != 175 || days[0].DownloadBytes != 1750 {
		t.Fatalf("day rollup mismatch: %#v", days)
	}
}

func TestSubscriptionFilterScopesAllQueries(t *testing.T) {
	repo, ctx := setupRepo(t)
	for _, sub := range []struct{ id, name string }{{"sub_1", "One"}, {"sub_2", "Two"}} {
		if _, err := repo.pool.Exec(ctx, `INSERT INTO subscriptions (id,name,url) VALUES ($1,$2,'http://example.com/sub')`, sub.id, sub.name); err != nil {
			t.Fatalf("seed subscription: %v", err)
		}
	}
	for _, e := range []struct {
		id, sub, name string
		port          int
	}{
		{"egr_one", "sub_1", "One", 18091}, {"egr_two", "sub_2", "Two", 18092},
	} {
		if _, err := repo.pool.Exec(ctx, `INSERT INTO egresses
			(id,name,subscription_id,node_name,listen_port,username,password) VALUES
			($1,$2,$3,'node-a',$4,'u','p')`, e.id, e.name, e.sub, e.port); err != nil {
			t.Fatalf("seed egress: %v", err)
		}
	}
	base := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, row := range []struct {
		id  string
		up  int64
	}{{"egr_one", 100}, {"egr_two", 900}} {
		if _, err := repo.pool.Exec(ctx, `INSERT INTO egress_usage_buckets
			(egress_id,bucket_start,upload_bytes,download_bytes,connections) VALUES ($1,$2,$3,0,1)`,
			row.id, base, row.up); err != nil {
			t.Fatalf("seed usage: %v", err)
		}
	}

	filter := Filter{Subscription: "sub_1"}
	summary, err := repo.Summary(ctx, filter)
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	if summary.UploadBytes != 100 || summary.ActiveEgresses != 1 {
		t.Fatalf("subscription summary must only include its egresses: %#v", summary)
	}
	buckets, err := repo.Trend(ctx, filter, "day")
	if err != nil {
		t.Fatalf("trend: %v", err)
	}
	if len(buckets) != 1 || buckets[0].UploadBytes != 100 {
		t.Fatalf("subscription trend mismatch: %#v", buckets)
	}
	groups, err := repo.ByEgress(ctx, filter)
	if err != nil {
		t.Fatalf("by egress: %v", err)
	}
	if len(groups) != 1 || groups[0].Key != "egr_one" {
		t.Fatalf("subscription groups mismatch: %#v", groups)
	}

	subGroups, err := repo.BySubscription(ctx, Filter{})
	if err != nil {
		t.Fatalf("by subscription: %v", err)
	}
	if len(subGroups) != 2 || subGroups[0].Key != "sub_2" || subGroups[0].UploadBytes != 900 {
		t.Fatalf("expected sub_2 to lead by traffic: %#v", subGroups)
	}
	if subGroups[1].Key != "sub_1" || subGroups[1].Name != "One" || subGroups[1].TotalBytes != 100 {
		t.Fatalf("sub_1 group mismatch: %#v", subGroups[1])
	}
}

func TestByEgressJoinsNamesAndSortsByTotal(t *testing.T) {
	repo, ctx := setupRepo(t)
	if _, err := repo.pool.Exec(ctx, `INSERT INTO subscriptions (id,name,url) VALUES ('sub_1','Sub','http://example.com/sub')`); err != nil {
		t.Fatalf("seed subscription: %v", err)
	}
	if _, err := repo.pool.Exec(ctx, `INSERT INTO egresses
		(id,name,subscription_id,node_name,listen_port,username,password) VALUES
		('egr_named','Named','sub_1','node-a',18091,'u','p')`); err != nil {
		t.Fatalf("seed egress: %v", err)
	}
	base := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, row := range []struct {
		id       string
		up, down int64
	}{{"egr_named", 10, 90}, {"egr_deleted", 500, 500}} {
		if _, err := repo.pool.Exec(ctx, `INSERT INTO egress_usage_buckets
			(egress_id,bucket_start,upload_bytes,download_bytes,connections) VALUES ($1,$2,$3,$4,1)`,
			row.id, base, row.up, row.down); err != nil {
			t.Fatalf("seed usage: %v", err)
		}
	}

	groups, err := repo.ByEgress(ctx, Filter{})
	if err != nil {
		t.Fatalf("by egress: %v", err)
	}
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups, got %#v", groups)
	}
	if groups[0].Key != "egr_deleted" || groups[0].TotalBytes != 1000 || groups[0].Name != "" {
		t.Fatalf("deleted egress must lead by total with empty name: %#v", groups[0])
	}
	if groups[1].Key != "egr_named" || groups[1].Name != "Named" || groups[1].TotalBytes != 100 {
		t.Fatalf("named egress mismatch: %#v", groups[1])
	}

	// Deleted egresses cannot be attributed to any subscription.
	subGroups, err := repo.BySubscription(ctx, Filter{})
	if err != nil {
		t.Fatalf("by subscription: %v", err)
	}
	if len(subGroups) != 1 || subGroups[0].Key != "sub_1" || subGroups[0].TotalBytes != 100 {
		t.Fatalf("deleted egress traffic must be excluded: %#v", subGroups)
	}
}
