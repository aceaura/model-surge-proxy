package config_test

import (
	"strings"
	"testing"

	"github.com/aceaura/model-surge-proxy/backend/kernel/config"
	_ "github.com/aceaura/model-surge-proxy/backend/kernel/hub/executor"
	LC "github.com/aceaura/model-surge-proxy/backend/kernel/listener/config"
)

func TestPrunedConfigurationSectionsFailExplicitly(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*config.RawConfig)
		message string
	}{
		{"global HTTP port", func(raw *config.RawConfig) { raw.Port = 8080 }, "global inbound ports"},
		{"global SOCKS port", func(raw *config.RawConfig) { raw.SocksPort = 1080 }, "global inbound ports"},
		{"global mixed port", func(raw *config.RawConfig) { raw.MixedPort = 7890 }, "global inbound ports"},
		{"TUN", func(raw *config.RawConfig) { raw.Tun.Enable = true }, "tun is disabled"},
		{"legacy Shadowsocks inbound", func(raw *config.RawConfig) { raw.ShadowSocksConfig = "ss://legacy" }, "legacy inbound servers"},
		{"generic tunnels", func(raw *config.RawConfig) { raw.Tunnels = append(raw.Tunnels, LC.Tunnel{}) }, "tunnel listeners"},
		{"iptables", func(raw *config.RawConfig) { raw.IPTables.Enable = true }, "iptables"},
		{"external controller", func(raw *config.RawConfig) { raw.ExternalController = "127.0.0.1:9090" }, "external controllers"},
		{"external UI", func(raw *config.RawConfig) { raw.ExternalUI = "ui" }, "external UI"},
		{"DNS listener", func(raw *config.RawConfig) { raw.DNS.Listen = "127.0.0.1:1053" }, "DNS server listen"},
		{"rule providers", func(raw *config.RawConfig) { raw.RuleProvider = map[string]map[string]any{"cn": {"type": "file"}} }, "rule providers"},
		{"sub rules", func(raw *config.RawConfig) { raw.SubRules = map[string][]string{"nested": {"MATCH,REJECT"}} }, "sub-rules"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			raw := config.DefaultRawConfig()
			test.mutate(raw)
			_, err := config.ParseRawConfig(raw)
			if err == nil || !strings.Contains(err.Error(), test.message) {
				t.Fatalf("ParseRawConfig error = %v, want substring %q", err, test.message)
			}
		})
	}

	for _, rule := range []string{"DOMAIN,example.com,REJECT", "MATCH,DIRECT", "MATCH,REJECT,no-resolve"} {
		raw := config.DefaultRawConfig()
		raw.Rule = []string{rule}
		if _, err := config.ParseRawConfig(raw); err == nil || !strings.Contains(err.Error(), "only") {
			t.Fatalf("rule %q error = %v, want explicit restricted-rule error", rule, err)
		}
	}
}
