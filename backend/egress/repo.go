package egress

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/cache"
	"github.com/aceaura/model-surge-proxy/backend/redact"
)

const columns = `id,name,subscription_id,node_name,listen_port,username,password,enabled,last_test,created_at,updated_at`

type Repo struct {
	pool  *pgxpool.Pool
	cache *cache.Cache
}

func NewRepo(pool *pgxpool.Pool, cache *cache.Cache) *Repo { return &Repo{pool: pool, cache: cache} }

type scanner interface{ Scan(...any) error }

func scan(s scanner) (Egress, error) {
	var value Egress
	var raw []byte
	if err := s.Scan(&value.ID, &value.Name, &value.SubscriptionID, &value.NodeName, &value.ListenPort,
		&value.Username, &value.Password, &value.Enabled, &raw, &value.CreatedAt, &value.UpdatedAt); err != nil {
		return Egress{}, err
	}
	if len(raw) != 0 && string(raw) != "null" {
		var result TestResult
		if err := json.Unmarshal(raw, &result); err != nil {
			return Egress{}, err
		}
		value.LastTest = &result
	}
	return value, nil
}

func (r *Repo) List(ctx context.Context) ([]Egress, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+columns+` FROM egresses ORDER BY name,id`)
	if err != nil {
		return nil, apperr.Wrap(apperr.StorageError, "list egresses", err)
	}
	defer rows.Close()
	out := []Egress{}
	for rows.Next() {
		value, scanErr := scan(rows)
		if scanErr != nil {
			return nil, apperr.Wrap(apperr.StorageError, "scan egress", scanErr)
		}
		out = append(out, value)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.StorageError, "list egresses", err)
	}
	return out, nil
}

func (r *Repo) Get(ctx context.Context, id string) (Egress, error) {
	return cache.ReadThrough(ctx, r.cache, cache.EgressKey(id), func() (Egress, error) {
		value, err := scan(r.pool.QueryRow(ctx, `SELECT `+columns+` FROM egresses WHERE id=$1`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return Egress{}, apperr.New(apperr.NotFound, fmt.Sprintf("egress %q not found", id))
		}
		if err != nil {
			return Egress{}, apperr.Wrap(apperr.StorageError, "read egress", err)
		}
		return value, nil
	})
}

// Create allocates the lowest free port and inserts the row in one transaction.
// The advisory lock makes concurrent lowest-port selection deterministic.
func (r *Repo) Create(ctx context.Context, value Egress, minPort, maxPort int) (Egress, error) {
	raw, err := encodeTest(value.LastTest)
	if err != nil {
		return Egress{}, err
	}
	if value.ID == "" {
		value.ID, err = newID()
		if err != nil {
			return Egress{}, apperr.Wrap(apperr.StorageError, "create egress", err)
		}
	}
	persist := func() error {
		tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
		if err != nil {
			return apperr.Wrap(apperr.StorageError, "begin egress creation", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		port, err := AllocatePort(ctx, tx, minPort, maxPort)
		if err != nil {
			return err
		}
		value.ListenPort = port
		now := time.Now().UTC()
		value.CreatedAt, value.UpdatedAt = now, now
		_, err = tx.Exec(ctx, `INSERT INTO egresses
			(id,name,subscription_id,node_name,listen_port,username,password,enabled,last_test,created_at,updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, value.ID, value.Name, value.SubscriptionID,
			value.NodeName, value.ListenPort, value.Username, value.Password, value.Enabled, raw, value.CreatedAt, value.UpdatedAt)
		if err != nil {
			return mapWriteError(err, value.Name)
		}
		if err := tx.Commit(ctx); err != nil {
			return apperr.Wrap(apperr.StorageError, "commit egress creation", err)
		}
		return nil
	}
	if err := cache.WriteThrough(ctx, r.cache, cache.EgressKey(value.ID), value, persist); err != nil {
		return Egress{}, err
	}
	return value, nil
}

func AllocatePort(ctx context.Context, tx pgx.Tx, minPort, maxPort int) (int, error) {
	if minPort < 1 || maxPort > 65535 || minPort > maxPort {
		return 0, apperr.New(apperr.InvalidRequest, "port_range: 端口区间无效")
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(1919250478)`); err != nil {
		return 0, apperr.Wrap(apperr.StorageError, "lock egress port allocation", err)
	}
	var port int
	err := tx.QueryRow(ctx, `SELECT candidate FROM generate_series($1::int,$2::int) AS candidate
		WHERE NOT EXISTS (SELECT 1 FROM egresses WHERE listen_port=candidate)
		ORDER BY candidate LIMIT 1`, minPort, maxPort).Scan(&port)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, apperr.New(apperr.InvalidRequest, "listen_port: 出口端口已用尽")
	}
	if err != nil {
		return 0, apperr.Wrap(apperr.StorageError, "allocate egress listener port", err)
	}
	return port, nil
}

// ReassignPorts moves every egress into the given range in stable creation
// order and returns previous/assigned ports keyed by egress ID. Candidates
// exclude ports held by any egress, so a same-range reshuffle can report
// exhaustion; migrating into a fresh range is the intended use.
func (r *Repo) ReassignPorts(ctx context.Context, minPort, maxPort int) (map[string]int, map[string]int, error) {
	if minPort < 1 || maxPort > 65535 || minPort > maxPort {
		return nil, nil, apperr.New(apperr.InvalidRequest, "port_range: 端口区间无效")
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, nil, apperr.Wrap(apperr.StorageError, "begin port reassignment", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(1919250478)`); err != nil {
		return nil, nil, apperr.Wrap(apperr.StorageError, "lock egress port allocation", err)
	}
	rows, err := tx.Query(ctx, `SELECT id, listen_port FROM egresses ORDER BY created_at, id`)
	if err != nil {
		return nil, nil, apperr.Wrap(apperr.StorageError, "list egress ports", err)
	}
	type row struct {
		id   string
		port int
	}
	egresses := []row{}
	for rows.Next() {
		var item row
		if err := rows.Scan(&item.id, &item.port); err != nil {
			rows.Close()
			return nil, nil, apperr.Wrap(apperr.StorageError, "scan egress port", err)
		}
		egresses = append(egresses, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, apperr.Wrap(apperr.StorageError, "list egress ports", err)
	}
	previous := map[string]int{}
	assigned := map[string]int{}
	if len(egresses) == 0 {
		return previous, assigned, tx.Commit(ctx)
	}
	freeRows, err := tx.Query(ctx, `SELECT candidate FROM generate_series($1::int,$2::int) AS candidate
		WHERE NOT EXISTS (SELECT 1 FROM egresses WHERE listen_port=candidate) ORDER BY candidate`, minPort, maxPort)
	if err != nil {
		return nil, nil, apperr.Wrap(apperr.StorageError, "list free ports", err)
	}
	free := []int{}
	for freeRows.Next() {
		var port int
		if err := freeRows.Scan(&port); err != nil {
			freeRows.Close()
			return nil, nil, apperr.Wrap(apperr.StorageError, "scan free port", err)
		}
		free = append(free, port)
	}
	freeRows.Close()
	if err := freeRows.Err(); err != nil {
		return nil, nil, apperr.Wrap(apperr.StorageError, "list free ports", err)
	}
	if len(free) < len(egresses) {
		return nil, nil, apperr.New(apperr.InvalidRequest, "port_range: 范围内空闲端口不足，无法迁移全部出口")
	}
	for i, item := range egresses {
		port := free[i]
		if _, err := tx.Exec(ctx, `UPDATE egresses SET listen_port=$1, updated_at=now() WHERE id=$2`, port, item.id); err != nil {
			return nil, nil, apperr.Wrap(apperr.StorageError, "reassign egress port", err)
		}
		previous[item.id] = item.port
		assigned[item.id] = port
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, apperr.Wrap(apperr.StorageError, "commit port reassignment", err)
	}
	keys := make([]string, 0, len(egresses))
	for _, item := range egresses {
		keys = append(keys, cache.EgressKey(item.id))
	}
	r.cache.Invalidate(ctx, keys...)
	return previous, assigned, nil
}

// RestorePorts rolls back a ReassignPorts call after a failed kernel apply.
func (r *Repo) RestorePorts(ctx context.Context, previous map[string]int) error {
	if len(previous) == 0 {
		return nil
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return apperr.Wrap(apperr.StorageError, "begin port restore", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(1919250478)`); err != nil {
		return apperr.Wrap(apperr.StorageError, "lock egress port allocation", err)
	}
	for id, port := range previous {
		if _, err := tx.Exec(ctx, `UPDATE egresses SET listen_port=$1 WHERE id=$2`, port, id); err != nil {
			return apperr.Wrap(apperr.StorageError, "restore egress port", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return apperr.Wrap(apperr.StorageError, "commit port restore", err)
	}
	keys := make([]string, 0, len(previous))
	for id := range previous {
		keys = append(keys, cache.EgressKey(id))
	}
	r.cache.Invalidate(ctx, keys...)
	return nil
}

// Insert restores an exact row after a failed reconciliation, whether the row
// was deleted or updated. Normal callers must use Create so listen ports remain
// transactionally allocated.
func (r *Repo) Insert(ctx context.Context, value Egress) (Egress, error) {
	raw, err := encodeTest(value.LastTest)
	if err != nil {
		return Egress{}, err
	}
	persist := func() error {
		_, err = r.pool.Exec(ctx, `INSERT INTO egresses
			(id,name,subscription_id,node_name,listen_port,username,password,enabled,last_test,created_at,updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
			ON CONFLICT (id) DO UPDATE SET name=EXCLUDED.name,subscription_id=EXCLUDED.subscription_id,
			node_name=EXCLUDED.node_name,listen_port=EXCLUDED.listen_port,username=EXCLUDED.username,
			password=EXCLUDED.password,enabled=EXCLUDED.enabled,last_test=EXCLUDED.last_test,
			created_at=EXCLUDED.created_at,updated_at=EXCLUDED.updated_at`, value.ID, value.Name, value.SubscriptionID,
			value.NodeName, value.ListenPort, value.Username, value.Password, value.Enabled, raw, value.CreatedAt, value.UpdatedAt)
		if err != nil {
			return mapWriteError(err, value.Name)
		}
		return nil
	}
	if err := cache.WriteThrough(ctx, r.cache, cache.EgressKey(value.ID), value, persist); err != nil {
		return Egress{}, err
	}
	return value, nil
}

func (r *Repo) Update(ctx context.Context, value Egress) (Egress, error) {
	existing, err := r.Get(ctx, value.ID)
	if err != nil {
		return Egress{}, err
	}
	value.ListenPort = existing.ListenPort
	value.LastTest = existing.LastTest
	value.CreatedAt = existing.CreatedAt
	value.UpdatedAt = time.Now().UTC()
	persist := func() error {
		tag, err := r.pool.Exec(ctx, `UPDATE egresses SET name=$2,subscription_id=$3,node_name=$4,
			username=$5,password=$6,enabled=$7,updated_at=$8 WHERE id=$1`, value.ID, value.Name,
			value.SubscriptionID, value.NodeName, value.Username, value.Password, value.Enabled, value.UpdatedAt)
		if err != nil {
			return mapWriteError(err, value.Name)
		}
		if tag.RowsAffected() == 0 {
			return apperr.New(apperr.NotFound, fmt.Sprintf("egress %q not found", value.ID))
		}
		return nil
	}
	if err := cache.WriteThrough(ctx, r.cache, cache.EgressKey(value.ID), value, persist); err != nil {
		return Egress{}, err
	}
	return value, nil
}

func (r *Repo) Delete(ctx context.Context, id string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM egresses WHERE id=$1`, id)
	if err != nil {
		return apperr.Wrap(apperr.StorageError, "delete egress", err)
	}
	if tag.RowsAffected() == 0 {
		return apperr.New(apperr.NotFound, fmt.Sprintf("egress %q not found", id))
	}
	r.cache.Invalidate(ctx, cache.EgressKey(id))
	return nil
}

func (r *Repo) SaveTest(ctx context.Context, id string, result TestResult) error {
	value, err := r.Get(ctx, id)
	if err != nil {
		return err
	}
	result.HTTP.Error = redact.Text(result.HTTP.Error, value.Password, value.Username)
	result.SOCKS5.Error = redact.Text(result.SOCKS5.Error, value.Password, value.Username)
	raw, err := encodeTest(&result)
	if err != nil {
		return err
	}
	value.LastTest = &result
	persist := func() error {
		tag, err := r.pool.Exec(ctx, `UPDATE egresses SET last_test=$2 WHERE id=$1`, id, raw)
		if err != nil {
			return apperr.Wrap(apperr.StorageError, "save egress test result", err)
		}
		if tag.RowsAffected() == 0 {
			return apperr.New(apperr.NotFound, fmt.Sprintf("egress %q not found", id))
		}
		return nil
	}
	return cache.WriteThrough(ctx, r.cache, cache.EgressKey(id), value, persist)
}

func encodeTest(result *TestResult) (any, error) {
	if result == nil {
		return nil, nil
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, apperr.Wrap(apperr.InvalidJSON, "encode egress test result", err)
	}
	return raw, nil
}

func mapWriteError(err error, name string) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return apperr.New(apperr.AlreadyExists, fmt.Sprintf("egress %q or listen port already exists", name))
		case "23503":
			return apperr.New(apperr.InvalidRequest, "subscription_id: 订阅不存在")
		case "23514":
			return apperr.New(apperr.InvalidRequest, "egress: 字段形态无效")
		}
	}
	return apperr.Wrap(apperr.StorageError, "write egress", err)
}
