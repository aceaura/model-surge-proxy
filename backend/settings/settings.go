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
)

type Settings struct {
	AdvertiseHost string `json:"advertise_host"`
	TestURL       string `json:"test_url"`
}

type Store interface {
	Get(context.Context) (Settings, error)
	Put(context.Context, Settings) error
}

type Service struct {
	repo           Store
	defaultTestURL string
}

func NewService(repo Store, defaultTestURL string) *Service {
	return &Service{repo: repo, defaultTestURL: defaultTestURL}
}

func (s *Service) Get(ctx context.Context) (Settings, error) {
	value, err := s.repo.Get(ctx)
	if err != nil {
		return Settings{}, err
	}
	if value.TestURL == "" {
		value.TestURL = s.defaultTestURL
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
	pool *pgxpool.Pool
}

func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

func (r *Repo) Get(ctx context.Context) (Settings, error) {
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
}

func (r *Repo) Put(ctx context.Context, value Settings) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return apperr.Wrap(apperr.InvalidJSON, "encode settings", err)
	}
	if _, err := r.pool.Exec(ctx, `INSERT INTO settings(key,value) VALUES ('service',$1)
		ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value,updated_at=now()`, raw); err != nil {
		return apperr.Wrap(apperr.StorageError, "write settings", err)
	}
	return nil
}
