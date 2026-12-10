package config

import (
	"strings"
	"testing"

	"github.com/aceaura/model-surge-proxy/backend/kernel/common/orderedmap"
	C "github.com/aceaura/model-surge-proxy/backend/kernel/constant"
)

func TestPrunedMatchersFailExplicitly(t *testing.T) {
	if _, err := parseFakeIPRules([]string{"MATCH,REJECT"}, nil); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("fake-ip rule error = %v", err)
	}
	if _, err := parseIPCIDR([]string{"geoip:cn"}, nil, "test", nil); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("geoip error = %v", err)
	}
	if _, err := parseDomain([]string{"geosite:cn"}, nil, "test", nil); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("geosite error = %v", err)
	}
	if _, err := parseIPRuleSet("cn", "test", nil); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("IP rule-set error = %v", err)
	}
	if _, err := parseDomainRuleSet("cn", "test", nil); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("domain rule-set error = %v", err)
	}

	policy := orderedmap.New[string, any]()
	policy.Set("geosite:cn", []string{"1.1.1.1"})
	if _, err := parseNameServerPolicy(policy, "test", nil, false, false); err == nil || !strings.Contains(err.Error(), "geosite") {
		t.Fatalf("nameserver geosite error = %v", err)
	}

	raw := DefaultRawConfig()
	raw.DNS.Fallback = []string{"8.8.8.8"}
	raw.DNS.FallbackFilter.GeoIP = true
	if _, err := parseDNS(raw, nil); err == nil || !strings.Contains(err.Error(), "fallback-filter.geoip") {
		t.Fatalf("fallback geoip error = %v", err)
	}
	raw = DefaultRawConfig()
	raw.DNS.EnhancedMode = C.DNSFakeIP
	raw.DNS.FakeIPFilterMode = C.FilterRule
	raw.DNS.FakeIPFilter = []string{"MATCH,REJECT"}
	if _, err := parseDNS(raw, nil); err == nil || !strings.Contains(err.Error(), "fake-ip-filter") {
		t.Fatalf("fake-ip filter error = %v", err)
	}
}
