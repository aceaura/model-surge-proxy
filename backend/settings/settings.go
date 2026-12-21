// Package settings persists the small set of runtime management settings.
package settings

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/cache"
)

type Settings struct {
	AdvertiseHost string `json:"advertise_host"`
	TestURL       string `json:"test_url"`
	EgressPortMin int    `json:"egress_port_min"`
	EgressPortMax int    `json:"egress_port_max"`
}

type Store interface {
	Get(context.Context) (Settings, error)
	Put(context.Context, Settings) error
}

type Service struct {
	repo           Store
	defaultTestURL string
	defaultMinPort int
	defaultMaxPort int
}

func NewService(repo Store, defaultTestURL string, defaultMinPort, defaultMaxPort int) *Service {
	return &Service{repo: repo, defaultTestURL: defaultTestURL,
		defaultMinPort: defaultMinPort, defaultMaxPort: defaultMaxPort}
}

func (s *Service) Get(ctx context.Context) (Settings, error) {
	value, err := s.repo.Get(ctx)
	if err != nil {
		return Settings{}, err
	}
	if value.TestURL == "" {
		value.TestURL = s.defaultTestURL
	}
	if value.EgressPortMin == 0 {
		value.EgressPortMin = s.defaultMinPort
	}
	if value.EgressPortMax == 0 {
		value.EgressPortMax = s.defaultMaxPort
	}
	return value, nil
}

func (s *Service) Put(ctx context.Context, value Settings) error {
	value.AdvertiseHost = strings.TrimSpace(value.AdvertiseHost)
	value.TestURL = strings.TrimSpace(value.TestURL)
	if value.TestURL == "" {
		value.TestURL = s.defaultTestURL
	}
	if err := ValidateHost(value.AdvertiseHost); err != nil {
		return err
	}
	parsed, err := url.Parse(value.TestURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return apperr.New(apperr.InvalidRequest, "test_url: 必须是有效的 http 或 https URL")
	}
	// A zero range keeps the stored one so older callers that only update
	// advertise_host/test_url never wipe the configured port range.
	if value.EgressPortMin == 0 && value.EgressPortMax == 0 {
		current, getErr := s.Get(ctx)
		if getErr != nil {
			return getErr
		}
		value.EgressPortMin, value.EgressPortMax = current.EgressPortMin, current.EgressPortMax
	}
	if value.EgressPortMin < 1 || value.EgressPortMax > 65535 || value.EgressPortMin > value.EgressPortMax {
		return apperr.New(apperr.InvalidRequest, "port_range: 端口区间无效（需 1 ≤ 起始 ≤ 结束 ≤ 65535）")
	}
	return s.repo.Put(ctx, value)
}

func (s *Service) TestURL(ctx context.Context) (string, error) {
	value, err := s.Get(ctx)
	return value.TestURL, err
}

func ValidateHost(host string) error {
	if host == "" {
		return nil
	}
	if strings.IndexFunc(host, unicode.IsSpace) >= 0 || strings.ContainsAny(host, "/?#@") || strings.Contains(host, "://") {
		return apperr.New(apperr.InvalidRequest, "advertise_host: 不能包含 scheme、路径、userinfo 或空白")
	}
	if strings.ContainsAny(host, "[]") {
		if len(host) < 3 || !strings.HasPrefix(host, "[") || !strings.HasSuffix(host, "]") || net.ParseIP(host[1:len(host)-1]) == nil {
			return apperr.New(apperr.InvalidRequest, "advertise_host: IPv6 地址无效")
		}
		return nil
	}
	if strings.Contains(host, ":") && net.ParseIP(host) == nil {
		return apperr.New(apperr.InvalidRequest, "advertise_host: IPv6 地址无效")
	}
	return nil
}

type Repo struct {
	pool  *pgxpool.Pool
	cache *cache.Cache
}

func NewRepo(pool *pgxpool.Pool, cache *cache.Cache) *Repo { return &Repo{pool: pool, cache: cache} }

func (r *Repo) Get(ctx context.Context) (Settings, error) {
	return cache.ReadThrough(ctx, r.cache, cache.SettingsKey(), func() (Settings, error) {
		var raw []byte
		err := r.pool.QueryRow(ctx, `SELECT value FROM settings WHERE key='service'`).Scan(&raw)
		if errors.Is(err, pgx.ErrNoRows) {
			return Settings{}, nil
		}
		if err != nil {
			return Settings{}, apperr.Wrap(apperr.StorageError, "read settings", err)
		}
		var value Settings
		if err := json.Unmarshal(raw, &value); err != nil {
			return Settings{}, apperr.Wrap(apperr.StorageError, "decode settings", err)
		}
		return value, nil
	})
}

func (r *Repo) Put(ctx context.Context, value Settings) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return apperr.Wrap(apperr.InvalidJSON, "encode settings", err)
	}
	persist := func() error {
		if _, err := r.pool.Exec(ctx, `INSERT INTO settings(key,value) VALUES ('service',$1)
			ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value,updated_at=now()`, raw); err != nil {
			return apperr.Wrap(apperr.StorageError, "write settings", err)
		}
		return nil
	}
	return cache.WriteThrough(ctx, r.cache, cache.SettingsKey(), value, persist)
}
