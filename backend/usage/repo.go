package usage

import (
	"context"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/kernel/tunnel/statistic"
)

type Repo struct {
	pool *pgxpool.Pool
}

func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

const filterWhere = `($1::text IS NULL OR egress_id = $1)
  AND ($2::timestamptz IS NULL OR bucket_start >= $2)
  AND ($3::timestamptz IS NULL OR bucket_start < $3)
  AND ($4::text IS NULL OR egress_id IN (SELECT id FROM egresses WHERE subscription_id = $4))`

func filterArgs(f Filter) (any, any, any, any) {
	var egress, start, end, subscription any
	if f.Egress != "" {
		egress = f.Egress
	}
	if !f.Start.IsZero() {
		start = f.Start
	}
	if !f.End.IsZero() {
		end = f.End
	}
	if f.Subscription != "" {
		subscription = f.Subscription
	}
	return egress, start, end, subscription
}

// RecordDeltas upserts one sampling period's counters into the current minute
// bucket of each egress.
func (r *Repo) RecordDeltas(ctx context.Context, deltas map[string]statistic.EgressUsageDelta) error {
	if len(deltas) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for id, delta := range deltas {
		batch.Queue(`INSERT INTO egress_usage_buckets (egress_id,bucket_start,upload_bytes,download_bytes,connections)
			VALUES ($1, date_trunc('minute', now()), $2, $3, $4)
			ON CONFLICT (egress_id,bucket_start) DO UPDATE SET
			  upload_bytes = egress_usage_buckets.upload_bytes + EXCLUDED.upload_bytes,
			  download_bytes = egress_usage_buckets.download_bytes + EXCLUDED.download_bytes,
			  connections = egress_usage_buckets.connections + EXCLUDED.connections,
			  updated_at = now()`, id, delta.Upload, delta.Download, delta.Connections)
	}
	results := r.pool.SendBatch(ctx, batch)
	defer results.Close()
	for range deltas {
		if _, err := results.Exec(); err != nil {
			return apperr.Wrap(apperr.StorageError, "record usage deltas", err)
		}
	}
	return nil
}

func (r *Repo) Summary(ctx context.Context, f Filter) (Summary, error) {
	egress, start, end, subscription := filterArgs(f)
	var out Summary
	err := r.pool.QueryRow(ctx, `SELECT COALESCE(SUM(upload_bytes),0), COALESCE(SUM(download_bytes),0),
		COALESCE(SUM(connections),0), COUNT(DISTINCT egress_id)
		FROM egress_usage_buckets WHERE `+filterWhere, egress, start, end, subscription).
		Scan(&out.UploadBytes, &out.DownloadBytes, &out.Connections, &out.ActiveEgresses)
	if err != nil {
		return Summary{}, apperr.Wrap(apperr.StorageError, "usage summary", err)
	}
	out.TotalBytes = out.UploadBytes + out.DownloadBytes
	return out, nil
}

// Trend rolls buckets up by hour or day. When both bounds are set the series
// is zero-filled so charts render a continuous timeline.
func (r *Repo) Trend(ctx context.Context, f Filter, granularity string) ([]Bucket, error) {
	egress, start, end, subscription := filterArgs(f)
	rows, err := r.pool.Query(ctx, `SELECT date_trunc($5, bucket_start), COALESCE(SUM(upload_bytes),0),
		COALESCE(SUM(download_bytes),0), COALESCE(SUM(connections),0)
		FROM egress_usage_buckets WHERE `+filterWhere+` GROUP BY 1 ORDER BY 1`,
		egress, start, end, subscription, granularity)
	if err != nil {
		return nil, apperr.Wrap(apperr.StorageError, "usage trend", err)
	}
	defer rows.Close()
	byStart := map[time.Time]Bucket{}
	for rows.Next() {
		var bucket Bucket
		if err := rows.Scan(&bucket.Bucket, &bucket.UploadBytes, &bucket.DownloadBytes, &bucket.Connections); err != nil {
			return nil, apperr.Wrap(apperr.StorageError, "scan usage trend", err)
		}
		bucket.Bucket = bucket.Bucket.UTC()
		byStart[bucket.Bucket] = bucket
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.StorageError, "usage trend", err)
	}
	step := time.Hour
	if granularity == "day" {
		step = 24 * time.Hour
	}
	out := []Bucket{}
	if f.Start.IsZero() || f.End.IsZero() {
		for _, bucket := range byStart {
			out = append(out, bucket)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Bucket.Before(out[j].Bucket) })
		return out, nil
	}
	cursor := f.Start.UTC().Truncate(step)
	endUTC := f.End.UTC()
	for cursor.Before(endUTC) {
		if bucket, ok := byStart[cursor]; ok {
			out = append(out, bucket)
		} else {
			out = append(out, Bucket{Bucket: cursor})
		}
		cursor = cursor.Add(step)
	}
	return out, nil
}

// BySubscription rolls buckets up to the owning subscription. Only egresses
// still present can be attributed; traffic of deleted egresses is excluded.
func (r *Repo) BySubscription(ctx context.Context, f Filter) ([]Group, error) {
	egress, start, end, subscription := filterArgs(f)
	rows, err := r.pool.Query(ctx, `SELECT s.id, s.name, COALESCE(SUM(b.upload_bytes),0),
		COALESCE(SUM(b.download_bytes),0), COALESCE(SUM(b.connections),0)
		FROM egress_usage_buckets b
		JOIN egresses e ON e.id = b.egress_id
		JOIN subscriptions s ON s.id = e.subscription_id
		WHERE ($1::text IS NULL OR b.egress_id = $1)
		  AND ($2::timestamptz IS NULL OR b.bucket_start >= $2)
		  AND ($3::timestamptz IS NULL OR b.bucket_start < $3)
		  AND ($4::text IS NULL OR e.subscription_id = $4)
		GROUP BY s.id, s.name
		ORDER BY SUM(b.upload_bytes)+SUM(b.download_bytes) DESC, s.id`, egress, start, end, subscription)
	if err != nil {
		return nil, apperr.Wrap(apperr.StorageError, "usage by subscription", err)
	}
	defer rows.Close()
	out := []Group{}
	for rows.Next() {
		var group Group
		if err := rows.Scan(&group.Key, &group.Name, &group.UploadBytes, &group.DownloadBytes, &group.Connections); err != nil {
			return nil, apperr.Wrap(apperr.StorageError, "scan usage by subscription", err)
		}
		group.TotalBytes = group.UploadBytes + group.DownloadBytes
		out = append(out, group)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.StorageError, "usage by subscription", err)
	}
	return out, nil
}

func (r *Repo) ByEgress(ctx context.Context, f Filter) ([]Group, error) {
	egress, start, end, subscription := filterArgs(f)
	rows, err := r.pool.Query(ctx, `SELECT b.egress_id, COALESCE(e.name,''), COALESCE(SUM(b.upload_bytes),0),
		COALESCE(SUM(b.download_bytes),0), COALESCE(SUM(b.connections),0)
		FROM egress_usage_buckets b LEFT JOIN egresses e ON e.id = b.egress_id
		WHERE ($1::text IS NULL OR b.egress_id = $1)
		  AND ($2::timestamptz IS NULL OR b.bucket_start >= $2)
		  AND ($3::timestamptz IS NULL OR b.bucket_start < $3)
		  AND ($4::text IS NULL OR e.subscription_id = $4)
		GROUP BY b.egress_id, e.name
		ORDER BY SUM(b.upload_bytes)+SUM(b.download_bytes) DESC, b.egress_id`, egress, start, end, subscription)
	if err != nil {
		return nil, apperr.Wrap(apperr.StorageError, "usage by egress", err)
	}
	defer rows.Close()
	out := []Group{}
	for rows.Next() {
		var group Group
		if err := rows.Scan(&group.Key, &group.Name, &group.UploadBytes, &group.DownloadBytes, &group.Connections); err != nil {
			return nil, apperr.Wrap(apperr.StorageError, "scan usage by egress", err)
		}
		group.TotalBytes = group.UploadBytes + group.DownloadBytes
		out = append(out, group)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.StorageError, "usage by egress", err)
	}
	return out, nil
}
