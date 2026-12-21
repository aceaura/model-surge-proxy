package subscription

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/cache"
	"github.com/aceaura/model-surge-proxy/backend/redact"
)

const columns = `id, name, url, auto_update, interval_minutes, node_count,
	updated_ok_at, last_error, last_error_at, created_at, updated_at`

type Repo struct {
	pool  *pgxpool.Pool
	cache *cache.Cache
}

func NewRepo(pool *pgxpool.Pool, cache *cache.Cache) *Repo { return &Repo{pool: pool, cache: cache} }

type scanner interface{ Scan(...any) error }

func scan(s scanner) (Subscription, error) {
	var value Subscription
	err := s.Scan(&value.ID, &value.Name, &value.URL, &value.AutoUpdate, &value.IntervalMinutes,
		&value.NodeCount, &value.UpdatedOKAt, &value.LastError, &value.LastErrorAt, &value.CreatedAt, &value.UpdatedAt)
	return value, err
}

func (r *Repo) List(ctx context.Context) ([]Subscription, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+columns+` FROM subscriptions ORDER BY name, id`)
	if err != nil {
		return nil, apperr.Wrap(apperr.StorageError, "list subscriptions", err)
	}
	defer rows.Close()
	out := []Subscription{}
	for rows.Next() {
		value, scanErr := scan(rows)
		if scanErr != nil {
			return nil, apperr.Wrap(apperr.StorageError, "scan subscription", scanErr)
		}
		out = append(out, value)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.StorageError, "list subscriptions", err)
	}
	return out, nil
}

func (r *Repo) Get(ctx context.Context, id string) (Subscription, error) {
	return cache.ReadThrough(ctx, r.cache, cache.SubscriptionKey(id), func() (Subscription, error) {
		value, err := scan(r.pool.QueryRow(ctx, `SELECT `+columns+` FROM subscriptions WHERE id=$1`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return Subscription{}, apperr.New(apperr.NotFound, fmt.Sprintf("subscription %q not found", id))
		}
		if err != nil {
			return Subscription{}, apperr.Wrap(apperr.StorageError, "read subscription", err)
		}
		return value, nil
	})
}

func (r *Repo) Create(ctx context.Context, value Subscription) (Subscription, error) {
	if value.ID == "" {
		id, err := newID()
		if err != nil {
			return Subscription{}, apperr.Wrap(apperr.StorageError, "create subscription", err)
		}
		value.ID = id
	}
	now := time.Now().UTC()
	value.CreatedAt, value.UpdatedAt = now, now
	persist := func() error {
		_, err := r.pool.Exec(ctx, `INSERT INTO subscriptions
			(id,name,url,auto_update,interval_minutes,node_count,updated_ok_at,last_error,last_error_at,created_at,updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, value.ID, value.Name, value.URL,
			value.AutoUpdate, value.IntervalMinutes, value.NodeCount, value.UpdatedOKAt, value.LastError,
			value.LastErrorAt, value.CreatedAt, value.UpdatedAt)
		if err != nil {
			return mapWriteError(err, value.Name)
		}
		return nil
	}
	if err := cache.WriteThrough(ctx, r.cache, cache.SubscriptionKey(value.ID), value, persist); err != nil {
		return Subscription{}, err
	}
	return value, nil
}

// Insert restores an exact row after failed reconciliation. Unlike Create, it
// preserves timestamps so a rolled-back delete has no observable side effects.
func (r *Repo) Insert(ctx context.Context, value Subscription) (Subscription, error) {
	persist := func() error {
		_, err := r.pool.Exec(ctx, `INSERT INTO subscriptions
			(id,name,url,auto_update,interval_minutes,node_count,updated_ok_at,last_error,last_error_at,created_at,updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, value.ID, value.Name, value.URL,
			value.AutoUpdate, value.IntervalMinutes, value.NodeCount, value.UpdatedOKAt, value.LastError,
			value.LastErrorAt, value.CreatedAt, value.UpdatedAt)
		if err != nil {
			return mapWriteError(err, value.Name)
		}
		return nil
	}
	if err := cache.WriteThrough(ctx, r.cache, cache.SubscriptionKey(value.ID), value, persist); err != nil {
		return Subscription{}, err
	}
	return value, nil
}

func (r *Repo) Update(ctx context.Context, value Subscription) (Subscription, error) {
	existing, err := r.Get(ctx, value.ID)
	if err != nil {
		return Subscription{}, err
	}
	value.NodeCount = existing.NodeCount
	value.UpdatedOKAt = existing.UpdatedOKAt
	value.LastError = existing.LastError
	value.LastErrorAt = existing.LastErrorAt
	value.CreatedAt = existing.CreatedAt
	value.UpdatedAt = time.Now().UTC()
	persist := func() error {
		tag, err := r.pool.Exec(ctx, `UPDATE subscriptions SET name=$2,url=$3,auto_update=$4,
			interval_minutes=$5,updated_at=$6 WHERE id=$1`, value.ID, value.Name, value.URL,
			value.AutoUpdate, value.IntervalMinutes, value.UpdatedAt)
		if err != nil {
			return mapWriteError(err, value.Name)
		}
		if tag.RowsAffected() == 0 {
			return apperr.New(apperr.NotFound, fmt.Sprintf("subscription %q not found", value.ID))
		}
		return nil
	}
	if err := cache.WriteThrough(ctx, r.cache, cache.SubscriptionKey(value.ID), value, persist); err != nil {
		return Subscription{}, err
	}
	return value, nil
}

func (r *Repo) Delete(ctx context.Context, id string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM subscriptions WHERE id=$1`, id)
	if isPGCode(err, "23503") {
		refs, refsErr := r.Refs(ctx, id)
		if refsErr != nil {
			return refsErr
		}
		return apperr.WithRefs(apperr.New(apperr.InUse, "subscription is in use: "+strings.Join(refs, ", ")), refs)
	}
	if err != nil {
		return apperr.Wrap(apperr.StorageError, "delete subscription", err)
	}
	if tag.RowsAffected() == 0 {
		return apperr.New(apperr.NotFound, fmt.Sprintf("subscription %q not found", id))
	}
	r.cache.Invalidate(ctx, cache.SubscriptionKey(id))
	return nil
}

func (r *Repo) Refs(ctx context.Context, id string) ([]string, error) {
	rows, err := r.pool.Query(ctx, `SELECT name FROM egresses WHERE subscription_id=$1 ORDER BY name,id`, id)
	if err != nil {
		return nil, apperr.Wrap(apperr.StorageError, "list subscription egress references", err)
	}
	defer rows.Close()
	refs := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, apperr.Wrap(apperr.StorageError, "scan subscription egress reference", err)
		}
		refs = append(refs, name)
	}
	return refs, rows.Err()
}

// RecordResult records a sanitized refresh result without replacing provider
// files. On failure the previous node count and success timestamp are kept.
func (r *Repo) RecordResult(ctx context.Context, id string, nodeCount int, okAt time.Time, updateErr error) error {
	if updateErr == nil {
		if okAt.IsZero() {
			okAt = time.Now().UTC()
		}
		tag, err := r.pool.Exec(ctx, `UPDATE subscriptions SET node_count=$2,updated_ok_at=$3,
			last_error='',last_error_at=NULL WHERE id=$1`, id, nodeCount, okAt)
		if err != nil {
			return apperr.Wrap(apperr.StorageError, "save subscription refresh result", err)
		}
		if tag.RowsAffected() == 0 {
			return apperr.New(apperr.NotFound, fmt.Sprintf("subscription %q not found", id))
		}
		r.cache.Invalidate(ctx, cache.SubscriptionKey(id))
		return nil
	}
	value, err := r.Get(ctx, id)
	if err != nil {
		return err
	}
	message := redact.Error(updateErr, value.URL)
	tag, err := r.pool.Exec(ctx, `UPDATE subscriptions SET last_error=$2,last_error_at=$3 WHERE id=$1`,
		id, message, time.Now().UTC())
	if err != nil {
		return apperr.Wrap(apperr.StorageError, "save subscription refresh error", err)
	}
	if tag.RowsAffected() == 0 {
		return apperr.New(apperr.NotFound, fmt.Sprintf("subscription %q not found", id))
	}
	r.cache.Invalidate(ctx, cache.SubscriptionKey(id))
	return nil
}

func mapWriteError(err error, name string) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return apperr.New(apperr.AlreadyExists, fmt.Sprintf("subscription %q already exists", name))
		case "23514":
			return apperr.New(apperr.InvalidRequest, "interval_minutes: 必须在 30–10080 分钟范围内")
		}
	}
	return apperr.Wrap(apperr.StorageError, "write subscription", err)
}

func isPGCode(err error, code string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == code
}
