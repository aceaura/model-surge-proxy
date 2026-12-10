package engine

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderEmptyAndTopology(t *testing.T) {
	empty, missing, err := Render(Desired{})
	if err != nil {
		t.Fatalf("render empty desired state: %v", err)
	}
	if len(missing) != 0 || len(empty["listeners"].([]any)) != 0 || len(empty["proxy-groups"].([]any)) != 0 {
		t.Fatalf("empty desired state produced runtime resources: %#v", empty)
	}

	dir := t.TempDir()
	writeProviderFixture(t, dir, "sub-b", "node-b", "shared")
	writeProviderFixture(t, dir, "sub-a", "node-a")
	desired := Desired{
		Bind:        "127.0.0.1",
		ProviderDir: dir,
		Subscriptions: []Subscription{
			{ID: "sub-b"}, {ID: "sub-a"},
		},
		Egresses: []Egress{
			{ID: "egr-z", SubscriptionID: "sub-b", NodeName: "shared", Enabled: true, ListenPort: 18083, Username: "username-z", Password: "password-z"},
			{ID: "egr-disabled", SubscriptionID: "sub-a", NodeName: "node-a", Enabled: false, ListenPort: 18084, Username: "username-d", Password: "password-d"},
			{ID: "egr-missing", SubscriptionID: "sub-a", NodeName: "absent", Enabled: true, ListenPort: 18081, Username: "username-m", Password: "password-m"},
			{ID: "egr-a", SubscriptionID: "sub-b", NodeName: "node-b", Enabled: true, ListenPort: 18082, Username: "username-a", Password: "password-a"},
		},
	}
	raw, missing, err := Render(desired)
	if err != nil {
		t.Fatalf("render topology: %v", err)
	}
	if got, want := strings.Join(missing, ","), "egr-missing"; got != want {
		t.Fatalf("missing = %q, want %q", got, want)
	}
	groups := raw["proxy-groups"].([]any)
	listeners := raw["listeners"].([]any)
	if len(groups) != 3 || len(listeners) != 3 {
		t.Fatalf("groups/listeners = %d/%d, want 3/3", len(groups), len(listeners))
	}
	wantOrder := []string{"egr-a", "egr-missing", "egr-z"}
	for i, want := range wantOrder {
		group := groups[i].(map[string]any)
		listener := listeners[i].(map[string]any)
		if group["name"] != want || listener["name"] != want || listener["proxy"] != want {
			t.Fatalf("entry %d is not sorted/matched %q: group=%v listener=%v", i, want, group["name"], listener["name"])
		}
		if listener["type"] != "mixed" || listener["udp"] != false {
			t.Fatalf("listener %q is not authenticated TCP mixed configuration: %#v", want, listener)
		}
		if got := group["proxies"].([]string); len(got) != 1 || got[0] != "REJECT" || group["empty-fallback"] != "REJECT" {
			t.Fatalf("group %q does not fail closed: %#v", want, group)
		}
	}
	missingGroup := groups[1].(map[string]any)
	if missingGroup["default-selected"] != "REJECT" || len(missingGroup["use"].([]string)) != 0 {
		t.Fatalf("missing node group can leave REJECT: %#v", missingGroup)
	}
	if got := groups[0].(map[string]any)["default-selected"]; got != "sub-b|node-b" {
		t.Fatalf("prefixed selection = %v", got)
	}
}

func TestRenderRejectsInvalidDesired(t *testing.T) {
	base := func(t *testing.T) Desired {
		dir := t.TempDir()
		writeProviderFixture(t, dir, "sub-a", "node-a")
		return Desired{
			Bind: "127.0.0.1", ProviderDir: dir,
			Subscriptions: []Subscription{{ID: "sub-a"}},
			Egresses:      []Egress{{ID: "egr-a", SubscriptionID: "sub-a", NodeName: "node-a", Enabled: true, ListenPort: 18080, Username: "username-a", Password: "password-a"}},
		}
	}
	tests := map[string]func(*Desired){
		"subscription id":        func(d *Desired) { d.Subscriptions[0].ID = "../escape" },
		"duplicate subscription": func(d *Desired) { d.Subscriptions = append(d.Subscriptions, d.Subscriptions[0]) },
		"provider directory":     func(d *Desired) { d.ProviderDir = "" },
		"egress id":              func(d *Desired) { d.Egresses[0].ID = "bad/id" },
		"duplicate egress":       func(d *Desired) { d.Egresses = append(d.Egresses, d.Egresses[0]) },
		"unknown subscription":   func(d *Desired) { d.Egresses[0].SubscriptionID = "sub-missing" },
		"empty node":             func(d *Desired) { d.Egresses[0].NodeName = "" },
		"oversized node":         func(d *Desired) { d.Egresses[0].NodeName = strings.Repeat("n", 513) },
		"node newline":           func(d *Desired) { d.Egresses[0].NodeName = "node\ninjected" },
		"listen port":            func(d *Desired) { d.Egresses[0].ListenPort = 0 },
		"duplicate port":         func(d *Desired) { other := d.Egresses[0]; other.ID = "egr-b"; d.Egresses = append(d.Egresses, other) },
		"bind":                   func(d *Desired) { d.Bind = "localhost" },
		"short username":         func(d *Desired) { d.Egresses[0].Username = "short" },
		"unsafe password":        func(d *Desired) { d.Egresses[0].Password = "password:with-colon" },
		"non ASCII credential":   func(d *Desired) { d.Egresses[0].Password = "密码密码密码密码" },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			desired := base(t)
			mutate(&desired)
			_, _, err := Render(desired)
			if !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("Render error = %v, want ErrInvalidConfig", err)
			}
		})
	}
}

func TestValidateRenderedConfigRejectsUnsafeMutations(t *testing.T) {
	newRaw := func(t *testing.T) map[string]any {
		dir := t.TempDir()
		writeProviderFixture(t, dir, "sub-a", "node-a", "node-b")
		raw, _, err := Render(Desired{
			Bind: "127.0.0.1", ProviderDir: dir,
			Subscriptions: []Subscription{{ID: "sub-a"}},
			Egresses:      []Egress{{ID: "egr-a", SubscriptionID: "sub-a", NodeName: "node-a", Enabled: true, ListenPort: 18080, Username: "username-a", Password: "password-a"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	group := func(raw map[string]any) map[string]any { return raw["proxy-groups"].([]any)[0].(map[string]any) }
	listener := func(raw map[string]any) map[string]any { return raw["listeners"].([]any)[0].(map[string]any) }
	tests := map[string]func(map[string]any){
		"nil": func(raw map[string]any) {
			for key := range raw {
				delete(raw, key)
			}
		},
		"forbidden tun":        func(raw map[string]any) { raw["tun"] = map[string]any{"enable": false} },
		"forbidden controller": func(raw map[string]any) { raw["external-controller"] = "" },
		"mode":                 func(raw map[string]any) { raw["mode"] = "global" },
		"direct rule":          func(raw map[string]any) { raw["rules"] = []string{"MATCH,DIRECT"} },
		"provider mapping":     func(raw map[string]any) { raw["proxy-providers"] = []any{} },
		"remote provider": func(raw map[string]any) {
			raw["proxy-providers"].(map[string]any)["sub-a"].(map[string]any)["type"] = "http"
		},
		"provider prefix": func(raw map[string]any) {
			raw["proxy-providers"].(map[string]any)["sub-a"].(map[string]any)["override"] = map[string]any{}
		},
		"fallback":                func(raw map[string]any) { group(raw)["empty-fallback"] = "DIRECT" },
		"static direct proxy":     func(raw map[string]any) { group(raw)["proxies"] = []string{"DIRECT"} },
		"unknown provider":        func(raw map[string]any) { group(raw)["use"] = []string{"sub-b"} },
		"foreign selection":       func(raw map[string]any) { group(raw)["default-selected"] = "sub-b|node-a" },
		"missing group":           func(raw map[string]any) { raw["proxy-groups"] = []any{} },
		"listener type":           func(raw map[string]any) { listener(raw)["type"] = "http" },
		"listener group":          func(raw map[string]any) { listener(raw)["proxy"] = "DIRECT" },
		"listener bind":           func(raw map[string]any) { listener(raw)["listen"] = "*" },
		"listener port":           func(raw map[string]any) { listener(raw)["port"] = 70000 },
		"listener UDP":            func(raw map[string]any) { listener(raw)["udp"] = true },
		"listener authentication": func(raw map[string]any) { listener(raw)["users"] = []any{} },
		"listener password":       func(raw map[string]any) { listener(raw)["users"].([]any)[0].(map[string]any)["password"] = "short" },
		"duplicate group":         func(raw map[string]any) { raw["proxy-groups"] = append(raw["proxy-groups"].([]any), group(raw)) },
		"duplicate listener": func(raw map[string]any) {
			other := map[string]any{}
			for key, value := range listener(raw) {
				other[key] = value
			}
			other["port"] = 18081
			raw["proxy-groups"] = append(raw["proxy-groups"].([]any), map[string]any{"name": "egr-b", "type": "select", "proxies": []string{"REJECT"}, "empty-fallback": "REJECT", "use": []string{}, "default-selected": "REJECT"})
			raw["listeners"] = append(raw["listeners"].([]any), other)
		},
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			raw := newRaw(t)
			mutate(raw)
			if err := ValidateRenderedConfig(raw); !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("validation error = %v, want ErrInvalidConfig", err)
			}
		})
	}
	if err := ValidateRenderedConfig(nil); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("nil validation error = %v", err)
	}
}

func writeProviderFixture(t *testing.T, dir, id string, nodes ...string) {
	t.Helper()
	var text strings.Builder
	text.WriteString("proxies:\n")
	for _, node := range nodes {
		text.WriteString("  - {name: " + node + ", type: socks5, server: 127.0.0.1, port: 1080}\n")
	}
	if err := os.WriteFile(filepath.Join(dir, id+".yaml"), []byte(text.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}
