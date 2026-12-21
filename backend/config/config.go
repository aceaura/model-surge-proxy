// Package config loads the service configuration from MSP_* environment
// variables. Required values are validated before any network listener starts.
package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultListen        = ":12354"
	defaultDataDir       = "/var/lib/msp"
	defaultEgressBind    = "0.0.0.0"
	defaultPortMin       = 17890
	defaultPortMax       = 17999
	defaultEgressTestURL = "https://www.gstatic.com/generate_204"
	defaultCacheTTL      = 5 * time.Minute
)

// Config is the validated process configuration. EgressLoopback is derived
// from EgressBind and is retained so callers cannot accidentally lose the
// security distinction between a local-only and a public listener.
type Config struct {
	PGDSN          string
	AdminKey       string
	CORSOrigins    []string
	RedisAddr      string
	CacheTTL       time.Duration
	Listen         string
	DataDir        string
	LogFile        string
	EgressBind     string
	EgressLoopback bool
	EgressPortMin  int
	EgressPortMax  int
	TestURL        string
}

// Getenv makes environment loading deterministic in tests.
type Getenv func(string) string

func Load() (Config, error) { return LoadFrom(os.Getenv) }

func LoadFrom(getenv Getenv) (Config, error) {
	var missing []string
	required := func(key string) string {
		value := strings.TrimSpace(getenv(key))
		if value == "" {
			missing = append(missing, key)
		}
		return value
	}

	cfg := Config{
		PGDSN:         required("MSP_PG_DSN"),
		AdminKey:      required("MSP_ADMIN_KEY"),
		RedisAddr:     strings.TrimSpace(getenv("MSP_REDIS_ADDR")),
		CacheTTL:      defaultCacheTTL,
		Listen:        defaultListen,
		DataDir:       defaultDataDir,
		LogFile:       strings.TrimSpace(getenv("MSP_LOG_FILE")),
		EgressBind:    defaultEgressBind,
		EgressPortMin: defaultPortMin,
		EgressPortMax: defaultPortMax,
		TestURL:       defaultEgressTestURL,
	}
	if len(missing) != 0 {
		return Config{}, fmt.Errorf("missing required config: %s", strings.Join(missing, ", "))
	}
	for key, destination := range map[string]*string{
		"MSP_LISTEN":      &cfg.Listen,
		"MSP_DATA_DIR":    &cfg.DataDir,
		"MSP_EGRESS_BIND": &cfg.EgressBind,
		"MSP_TEST_URL":    &cfg.TestURL,
	} {
		if value := strings.TrimSpace(getenv(key)); value != "" {
			*destination = value
		}
	}

	ip := net.ParseIP(cfg.EgressBind)
	if ip == nil {
		return Config{}, fmt.Errorf("invalid MSP_EGRESS_BIND: must be an IP address")
	}
	cfg.EgressLoopback = ip.IsLoopback()

	var err error
	if cfg.CORSOrigins, err = parseCORSOrigins(getenv("MSP_CORS_ORIGINS")); err != nil {
		return Config{}, err
	}
	if cfg.CacheTTL, err = duration(getenv, "MSP_CACHE_TTL", defaultCacheTTL); err != nil {
		return Config{}, err
	}
	if cfg.EgressPortMin, err = port(getenv, "MSP_EGRESS_PORT_MIN", defaultPortMin); err != nil {
		return Config{}, err
	}
	if cfg.EgressPortMax, err = port(getenv, "MSP_EGRESS_PORT_MAX", defaultPortMax); err != nil {
		return Config{}, err
	}
	if cfg.EgressPortMin > cfg.EgressPortMax {
		return Config{}, fmt.Errorf("invalid MSP_EGRESS_PORT_MIN/MAX: min must not exceed max")
	}
	parsedURL, err := url.Parse(cfg.TestURL)
	if err != nil || parsedURL.Host == "" || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") {
		return Config{}, fmt.Errorf("invalid MSP_TEST_URL: must be an absolute http or https URL")
	}
	if strings.TrimSpace(cfg.Listen) == "" || strings.TrimSpace(cfg.DataDir) == "" {
		return Config{}, fmt.Errorf("MSP_LISTEN and MSP_DATA_DIR must not be empty")
	}
	return cfg, nil
}

func parseCORSOrigins(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var origins []string
	for _, part := range strings.Split(raw, ",") {
		origin := strings.TrimSpace(part)
		if origin == "" {
			continue
		}
		parsed, err := url.Parse(origin)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
			(parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.ForceQuery ||
			parsed.Fragment != "" || strings.Contains(origin, "#") || parsed.User != nil {
			return nil, fmt.Errorf("invalid MSP_CORS_ORIGINS: entries must be absolute http(s) origins without path, query, fragment, or user information")
		}
		origins = append(origins, origin)
	}
	return origins, nil
}

func duration(getenv Getenv, key string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(getenv(key))
	if raw == "" {
		return fallback, nil
	}
	value, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %v", key, err)
	}
	if value <= 0 {
		return 0, fmt.Errorf("invalid %s: must be positive", key)
	}
	return value, nil
}

func port(getenv Getenv, key string, fallback int) (int, error) {
	raw := strings.TrimSpace(getenv(key))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 || value > 65535 {
		return 0, fmt.Errorf("invalid %s: must be an integer between 1 and 65535", key)
	}
	return value, nil
}
