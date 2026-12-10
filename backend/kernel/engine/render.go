package engine

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// Render returns an in-memory Mihomo RawConfig representation and a sorted list
// of enabled egress IDs whose selected node is absent from the current provider
// file. Those egresses receive a REJECT-only select group. Provider files are
// read from Desired.ProviderDir; Render never fetches a subscription.
func Render(d Desired) (map[string]any, []string, error) {
	raw := map[string]any{
		"mode":            "rule",
		"log-level":       "info",
		"ipv6":            true,
		"allow-lan":       false,
		"profile":         map[string]any{"store-selected": false, "store-fake-ip": false},
		"proxy-providers": map[string]any{},
		"proxy-groups":    []any{},
		"listeners":       []any{},
		"rules":           []string{"MATCH,REJECT"},
	}
	providers := raw["proxy-providers"].(map[string]any)
	subscriptions := make(map[string]struct{}, len(d.Subscriptions))
	for _, sub := range d.Subscriptions {
		if err := ValidateID(sub.ID); err != nil {
			return nil, nil, invalid("subscription id: %v", err)
		}
		if _, exists := subscriptions[sub.ID]; exists {
			return nil, nil, invalid("duplicate subscription %s", sub.ID)
		}
		subscriptions[sub.ID] = struct{}{}
		if d.ProviderDir == "" {
			return nil, nil, invalid("provider directory is required when subscriptions exist")
		}
		providers[sub.ID] = map[string]any{
			"type":         "file",
			"path":         filepath.Join(d.ProviderDir, sub.ID+".yaml"),
			"interval":     0,
			"health-check": map[string]any{"enable": false},
			"override":     map[string]any{"additional-prefix": sub.ID + "|"},
		}
	}

	enabled := make([]Egress, 0, len(d.Egresses))
	allIDs := make(map[string]struct{}, len(d.Egresses))
	for _, egress := range d.Egresses {
		if err := ValidateID(egress.ID); err != nil {
			return nil, nil, invalid("egress id: %v", err)
		}
		if _, exists := allIDs[egress.ID]; exists {
			return nil, nil, invalid("duplicate egress %s", egress.ID)
		}
		allIDs[egress.ID] = struct{}{}
		if egress.Enabled {
			enabled = append(enabled, egress)
		}
	}
	sort.Slice(enabled, func(i, j int) bool { return enabled[i].ID < enabled[j].ID })
	seenIDs := make(map[string]struct{}, len(enabled))
	seenPorts := make(map[int]string, len(enabled))
	nodeSets := map[string]map[string]bool{}
	missing := []string{}
	groups := make([]any, 0, len(enabled))
	listeners := make([]any, 0, len(enabled))
	for _, egress := range enabled {
		if _, exists := seenIDs[egress.ID]; exists {
			return nil, nil, invalid("duplicate egress %s", egress.ID)
		}
		seenIDs[egress.ID] = struct{}{}
		if _, ok := subscriptions[egress.SubscriptionID]; !ok {
			return nil, nil, invalid("egress %s references a missing subscription", egress.ID)
		}
		if egress.NodeName == "" || utf8.RuneCountInString(egress.NodeName) > 512 || !utf8.ValidString(egress.NodeName) || strings.ContainsAny(egress.NodeName, "\x00\r\n") {
			return nil, nil, invalid("egress %s has an invalid node name", egress.ID)
		}
		if egress.ListenPort < 1 || egress.ListenPort > 65535 {
			return nil, nil, invalid("egress %s has an invalid listen port", egress.ID)
		}
		if previous, exists := seenPorts[egress.ListenPort]; exists {
			return nil, nil, invalid("egresses %s and %s share listen port %d", previous, egress.ID, egress.ListenPort)
		}
		seenPorts[egress.ListenPort] = egress.ID
		if err := validateBind(d.Bind); err != nil {
			return nil, nil, invalid("egress %s: %v", egress.ID, err)
		}
		if err := validateCredential("username", egress.Username); err != nil {
			return nil, nil, invalid("egress %s: %v", egress.ID, err)
		}
		if err := validateCredential("password", egress.Password); err != nil {
			return nil, nil, invalid("egress %s: %v", egress.ID, err)
		}

		nodes, ok := nodeSets[egress.SubscriptionID]
		if !ok {
			var err error
			nodes, err = readProviderNodes(filepath.Join(d.ProviderDir, egress.SubscriptionID+".yaml"))
			if err != nil {
				return nil, nil, invalid("read provider %s: %v", egress.SubscriptionID, err)
			}
			nodeSets[egress.SubscriptionID] = nodes
		}
		group := map[string]any{
			"name":           egress.ID,
			"type":           "select",
			"proxies":        []string{"REJECT"},
			"empty-fallback": "REJECT",
		}
		if nodes[egress.NodeName] {
			group["use"] = []string{egress.SubscriptionID}
			group["default-selected"] = egress.SubscriptionID + "|" + egress.NodeName
		} else {
			group["use"] = []string{}
			group["default-selected"] = "REJECT"
			missing = append(missing, egress.ID)
		}
		groups = append(groups, group)
		listeners = append(listeners, map[string]any{
			"name":   egress.ID,
			"type":   "mixed",
			"listen": d.Bind,
			"port":   egress.ListenPort,
			"proxy":  egress.ID,
			"users":  []any{map[string]any{"username": egress.Username, "password": egress.Password}},
			"udp":    false,
		})
	}
	raw["proxy-groups"] = groups
	raw["listeners"] = listeners
	if err := ValidateRenderedConfig(raw); err != nil {
		return nil, nil, err
	}
	return raw, missing, nil
}

// ValidateID rejects identifiers that could alter group/provider references or
// become YAML/path injection points. IDs generated by proxy services (sub_* and
// egr_*) satisfy this rule.
func ValidateID(id string) error {
	if id == "" || len(id) > 128 || id[0] == '-' || id[0] == '_' {
		return errors.New("must be non-empty, at most 128 bytes, and start with a letter or digit")
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			continue
		}
		return errors.New("must contain only ASCII letters, digits, underscore, and hyphen")
	}
	return nil
}

func validateBind(bind string) error {
	ip, err := netip.ParseAddr(bind)
	if err != nil {
		return errors.New("listen bind must be an IP address")
	}
	if !ip.IsValid() {
		return errors.New("listen bind is invalid")
	}
	return nil
}

func validateCredential(kind, value string) error {
	if len(value) < 8 || len(value) > 128 || !utf8.ValidString(value) {
		return fmt.Errorf("%s must contain 8 to 128 URL-safe characters", kind)
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '~' || r == '-' {
			continue
		}
		return fmt.Errorf("%s must contain only ASCII letters, digits, dot, underscore, tilde, and hyphen", kind)
	}
	return nil
}

func readProviderNodes(path string) (map[string]bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	var document struct {
		Proxies []struct {
			Name string `yaml:"name"`
		} `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil, err
	}
	nodes := make(map[string]bool, len(document.Proxies))
	for _, proxy := range document.Proxies {
		if proxy.Name != "" {
			nodes[proxy.Name] = true
		}
	}
	return nodes, nil
}

// ValidateRenderedConfig is the fail-closed safety boundary used by Render and
// available to mutation tests. Forbidden features are rejected by key presence,
// even when a caller attempts to mark them disabled.
func ValidateRenderedConfig(raw map[string]any) error {
	if raw == nil {
		return invalid("rendered config is nil")
	}
	for _, key := range []string{
		"tun", "dns", "port", "socks-port", "mixed-port", "redir-port", "tproxy-port",
		"external-controller", "external-controller-tls", "external-controller-unix", "external-controller-pipe",
		"external-ui", "external-ui-url", "external-ui-name", "tunnels", "iptables", "rule-providers", "sub-rules",
		"tuic-server", "ss-config", "vmess-config",
	} {
		if _, found := raw[key]; found {
			return invalid("rendered config contains forbidden key %s", key)
		}
	}
	if raw["mode"] != "rule" {
		return invalid("rendered mode must be rule")
	}
	rules, ok := stringSlice(raw["rules"])
	if !ok || len(rules) != 1 || rules[0] != "MATCH,REJECT" {
		return invalid("rendered rules must contain only MATCH,REJECT")
	}

	providerConfigs, ok := raw["proxy-providers"].(map[string]any)
	if !ok {
		return invalid("proxy-providers must be a mapping")
	}
	for id, value := range providerConfigs {
		if err := ValidateID(id); err != nil {
			return invalid("provider id: %v", err)
		}
		provider, ok := value.(map[string]any)
		if !ok || provider["type"] != "file" {
			return invalid("provider %s must be a file provider", id)
		}
		if path, ok := provider["path"].(string); !ok || path == "" {
			return invalid("provider %s requires a path", id)
		}
		if interval, ok := provider["interval"].(int); !ok || interval != 0 {
			return invalid("provider %s must disable interval refresh", id)
		}
		healthCheck, ok := provider["health-check"].(map[string]any)
		if !ok || healthCheck["enable"] != false {
			return invalid("provider %s must disable health checks", id)
		}
		override, ok := provider["override"].(map[string]any)
		if !ok || override["additional-prefix"] != id+"|" {
			return invalid("provider %s has an invalid node prefix", id)
		}
	}

	groupsValue, ok := raw["proxy-groups"].([]any)
	if !ok {
		return invalid("proxy-groups must be a list")
	}
	groups := make(map[string]map[string]any, len(groupsValue))
	for _, item := range groupsValue {
		group, ok := item.(map[string]any)
		if !ok {
			return invalid("proxy group must be a mapping")
		}
		name, ok := group["name"].(string)
		if !ok || ValidateID(name) != nil || group["type"] != "select" {
			return invalid("every proxy group must be a select group with a valid id")
		}
		if _, duplicate := groups[name]; duplicate {
			return invalid("duplicate proxy group %s", name)
		}
		proxies, ok := stringSlice(group["proxies"])
		if !ok || len(proxies) != 1 || proxies[0] != "REJECT" || group["empty-fallback"] != "REJECT" {
			return invalid("proxy group %s must fail closed with REJECT", name)
		}
		uses, ok := stringSlice(group["use"])
		if !ok || len(uses) > 1 {
			return invalid("proxy group %s must use at most one provider", name)
		}
		selected, ok := group["default-selected"].(string)
		if !ok {
			return invalid("proxy group %s requires a default selection", name)
		}
		if len(uses) == 0 {
			if selected != "REJECT" {
				return invalid("node-missing group %s must select REJECT", name)
			}
		} else {
			if _, found := providerConfigs[uses[0]]; !found {
				return invalid("proxy group %s references unknown provider %s", name, uses[0])
			}
			if !strings.HasPrefix(selected, uses[0]+"|") || len(selected) == len(uses[0])+1 {
				return invalid("proxy group %s selects a node outside its provider", name)
			}
		}
		groups[name] = group
	}

	listeners, ok := raw["listeners"].([]any)
	if !ok {
		return invalid("listeners must be a list")
	}
	if len(listeners) != len(groups) {
		return invalid("every egress must have exactly one listener and select group")
	}
	seenPorts := make(map[int]struct{}, len(listeners))
	seenListeners := make(map[string]struct{}, len(listeners))
	for _, item := range listeners {
		listener, ok := item.(map[string]any)
		if !ok {
			return invalid("listener must be a mapping")
		}
		if listener["type"] != "mixed" {
			return invalid("every listener must be mixed")
		}
		name, nameOK := listener["name"].(string)
		if !nameOK || listener["proxy"] != name {
			return invalid("listener name and direct proxy group must match")
		}
		if _, found := groups[name]; !found {
			return invalid("listener %s has no matching select group", name)
		}
		if _, duplicate := seenListeners[name]; duplicate {
			return invalid("listener %s is duplicated", name)
		}
		seenListeners[name] = struct{}{}
		bind, ok := listener["listen"].(string)
		if !ok || validateBind(bind) != nil {
			return invalid("listener %s has an invalid bind address", name)
		}
		port, ok := listener["port"].(int)
		if !ok || port < 1 || port > 65535 {
			return invalid("listener %s has an invalid port", name)
		}
		if _, duplicate := seenPorts[port]; duplicate {
			return invalid("listener port %d is duplicated", port)
		}
		seenPorts[port] = struct{}{}
		if udp, exists := listener["udp"]; !exists || udp != false {
			return invalid("mixed listener UDP must be false")
		}
		users, ok := listener["users"].([]any)
		if !ok || len(users) == 0 {
			return invalid("every listener must have authenticated users")
		}
		for _, item := range users {
			user, ok := item.(map[string]any)
			if !ok {
				return invalid("listener user must be a mapping")
			}
			username, usernameOK := user["username"].(string)
			password, passwordOK := user["password"].(string)
			if !usernameOK || !passwordOK || validateCredential("username", username) != nil || validateCredential("password", password) != nil {
				return invalid("listener users require valid URL-safe credentials")
			}
		}
	}
	return nil
}

func stringSlice(value any) ([]string, bool) {
	switch values := value.(type) {
	case []string:
		return values, true
	case []any:
		out := make([]string, len(values))
		for i, value := range values {
			text, ok := value.(string)
			if !ok {
				return nil, false
			}
			out[i] = text
		}
		return out, true
	default:
		return nil, false
	}
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidConfig, fmt.Sprintf(format, args...))
}
