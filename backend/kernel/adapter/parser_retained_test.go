package adapter

import (
	"encoding/base64"
	"testing"

	C "github.com/aceaura/model-surge-proxy/backend/kernel/constant"
)

func TestRequiredOutboundProtocolsRemainRegistered(t *testing.T) {
	key := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	tests := []struct {
		name    string
		config  map[string]any
		adapter C.AdapterType
	}{
		{"ss", map[string]any{"type": "ss", "server": "127.0.0.1", "port": 8388, "cipher": "aes-128-gcm", "password": "secret"}, C.Shadowsocks},
		{"ssr", map[string]any{"type": "ssr", "server": "127.0.0.1", "port": 8388, "cipher": "aes-128-cfb", "password": "secret", "obfs": "plain", "protocol": "origin"}, C.ShadowsocksR},
		{"vmess", map[string]any{"type": "vmess", "server": "127.0.0.1", "port": 443, "uuid": "123e4567-e89b-12d3-a456-426614174000", "alterId": 0, "cipher": "auto"}, C.Vmess},
		{"vless", map[string]any{"type": "vless", "server": "127.0.0.1", "port": 443, "uuid": "123e4567-e89b-12d3-a456-426614174000"}, C.Vless},
		{"trojan", map[string]any{"type": "trojan", "server": "127.0.0.1", "port": 443, "password": "secret", "skip-cert-verify": true}, C.Trojan},
		{"hysteria", map[string]any{"type": "hysteria", "server": "127.0.0.1", "port": 443, "up": "10 Mbps", "down": "20 Mbps", "auth-str": "secret", "skip-cert-verify": true}, C.Hysteria},
		{"hysteria2", map[string]any{"type": "hysteria2", "server": "127.0.0.1", "port": 443, "password": "secret", "skip-cert-verify": true}, C.Hysteria2},
		{"tuic", map[string]any{"type": "tuic", "server": "127.0.0.1", "port": 443, "token": "secret", "skip-cert-verify": true}, C.Tuic},
		{"wireguard", map[string]any{"type": "wireguard", "server": "127.0.0.1", "port": 51820, "ip": "10.0.0.2", "private-key": key, "public-key": key}, C.WireGuard},
		{"socks5", map[string]any{"type": "socks5", "server": "127.0.0.1", "port": 1080}, C.Socks5},
		{"http", map[string]any{"type": "http", "server": "127.0.0.1", "port": 8080}, C.Http},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			config := make(map[string]any, len(test.config)+1)
			for key, value := range test.config {
				config[key] = value
			}
			config["name"] = test.name
			proxy, err := ParseProxy(config)
			if err != nil {
				t.Fatalf("ParseProxy(%s): %v", test.name, err)
			}
			defer proxy.Close()
			if got := proxy.Type(); got != test.adapter {
				t.Fatalf("adapter type = %v, want %v", got, test.adapter)
			}
			if proxy.Name() != test.name || proxy.Addr() == "" {
				t.Fatalf("parsed proxy identity = %q %q", proxy.Name(), proxy.Addr())
			}
		})
	}
}
