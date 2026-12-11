// Package usage aggregates per-egress proxy traffic sampled from the fused
// kernel into minute buckets, and serves time-range rollups for the admin API.
package usage

import (
	"context"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/kernel/tunnel/statistic"
	"github.com/aceaura/model-surge-proxy/backend/ringlog"
)

// Filter bounds a usage query. Zero Start/End leave that side unbounded.
// Subscription restricts to the egresses currently belonging to that
// subscription; traffic of deleted egresses only matches the unfiltered view.
type Filter struct {
	Egress       string
	Subscription string
	Start        time.Time
	End          time.Time
}

type Summary struct {
	UploadBytes    int64 `json:"upload_bytes"`
	DownloadBytes  int64 `json:"download_bytes"`
	TotalBytes     int64 `json:"total_bytes"`
	Connections    int64 `json:"connections"`
	ActiveEgresses int64 `json:"active_egresses"`
}

type Bucket struct {
	Bucket        time.Time `json:"bucket"`
	UploadBytes   int64     `json:"upload_bytes"`
	DownloadBytes int64     `json:"download_bytes"`
	Connections   int64     `json:"connections"`
}

type Group struct {
	Key           string `json:"key"`
	Name          string `json:"name,omitempty"`
	UploadBytes   int64  `json:"upload_bytes"`
	DownloadBytes int64  `json:"download_bytes"`
	TotalBytes    int64  `json:"total_bytes"`
	Connections   int64  `json:"connections"`
}

// Sampler drains the kernel's per-egress counters into PostgreSQL on a fixed
// interval, with a final flush on shutdown so no traffic is lost.
type Sampler struct {
	repo     *Repo
	interval time.Duration
}

func NewSampler(repo *Repo) *Sampler {
	return &Sampler{repo: repo, interval: 30 * time.Second}
}

func (s *Sampler) Flush(ctx context.Context) error {
	return s.repo.RecordDeltas(ctx, statistic.DrainEgressUsage())
}

func (s *Sampler) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := s.Flush(flushCtx); err != nil {
				ringlog.Push(ringlog.LevelWarn, "usage", "final flush: "+err.Error())
			}
			return
		case <-ticker.C:
			if err := s.Flush(ctx); err != nil {
				ringlog.Push(ringlog.LevelWarn, "usage", "flush: "+err.Error())
			}
		}
	}
}
