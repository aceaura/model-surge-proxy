package config

import (
	"strings"
	"testing"
)

func environment(values map[string]string) Getenv {
	return func(key string) string { return values[key] }
}

func validEnvironment() map[string]string {
	return map[string]string{
		"MSP_PG_DSN":    "postgres://user:super-secret@db.example/msp",
		"MSP_ADMIN_KEY": "another-secret",
	}
}

func TestLoadFromDefaults(t *testing.T) {
	cfg, err := LoadFrom(environment(validEnvironment()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != ":12354" || cfg.DataDir != "/var/lib/msp" || cfg.EgressBind != "0.0.0.0" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.EgressPortMin != 17890 || cfg.EgressPortMax != 17999 {
		t.Fatalf("unexpected port range: %d-%d", cfg.EgressPortMin, cfg.EgressPortMax)
	}
	if cfg.TestURL != defaultEgressTestURL || cfg.EgressLoopback {
		t.Fatalf("unexpected test URL or loopback flag: %+v", cfg)
	}
}

func TestLoadFromValidation(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(map[string]string)
		want   string
	}{
		{name: "missing dsn", mutate: func(env map[string]string) { delete(env, "MSP_PG_DSN") }, want: "MSP_PG_DSN"},
		{name: "missing key", mutate: func(env map[string]string) { delete(env, "MSP_ADMIN_KEY") }, want: "MSP_ADMIN_KEY"},
		{name: "non numeric port", mutate: func(env map[string]string) { env["MSP_EGRESS_PORT_MIN"] = "x" }, want: "MSP_EGRESS_PORT_MIN"},
		{name: "zero port", mutate: func(env map[string]string) { env["MSP_EGRESS_PORT_MAX"] = "0" }, want: "MSP_EGRESS_PORT_MAX"},
		{name: "large port", mutate: func(env map[string]string) { env["MSP_EGRESS_PORT_MAX"] = "65536" }, want: "MSP_EGRESS_PORT_MAX"},
		{name: "reversed range", mutate: func(env map[string]string) { env["MSP_EGRESS_PORT_MIN"] = "18000" }, want: "min must not exceed max"},
		{name: "host instead of IP", mutate: func(env map[string]string) { env["MSP_EGRESS_BIND"] = "localhost" }, want: "MSP_EGRESS_BIND"},
		{name: "bad test URL", mutate: func(env map[string]string) { env["MSP_TEST_URL"] = "file:///secret" }, want: "MSP_TEST_URL"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			env := validEnvironment()
			test.mutate(env)
			_, err := LoadFrom(environment(env))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error=%v, want substring %q", err, test.want)
			}
			if strings.Contains(err.Error(), "super-secret") || strings.Contains(err.Error(), "another-secret") {
				t.Fatalf("configuration error leaked a secret: %v", err)
			}
		})
	}
}

func TestLoadFromLoopbackAndOverrides(t *testing.T) {
	env := validEnvironment()
	env["MSP_EGRESS_BIND"] = "::1"
	env["MSP_LISTEN"] = "127.0.0.1:0"
	env["MSP_DATA_DIR"] = t.TempDir()
	env["MSP_EGRESS_PORT_MIN"] = "20000"
	env["MSP_EGRESS_PORT_MAX"] = "20001"
	cfg, err := LoadFrom(environment(env))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.EgressLoopback || cfg.EgressPortMin != 20000 || cfg.EgressPortMax != 20001 {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}
