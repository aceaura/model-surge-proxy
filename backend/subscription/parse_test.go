package subscription

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/redact"
)

const testClashYAML = `proxies:
  - name: node-a
    type: ss
    server: example.com
    port: 443
    password: node-secret
`

func TestParseFormatsAndValidation(t *testing.T) {
	proxies, err := Parse([]byte(testClashYAML))
	if err != nil || len(proxies) != 1 || proxies[0]["name"] != "node-a" {
		t.Fatalf("parse Clash YAML: proxies=%#v err=%v", proxies, err)
	}
	if got := redact.Text("node-secret"); strings.Contains(got, "node-secret") {
		t.Fatalf("node password was not registered: %q", got)
	}

	credentialYAML := `proxies:
  - name: credentials
    type: vmess
    server: example.com
    port: 443
    uuid: uuid-secret-value
    passwd: passwd-secret-value
    private-key: private-key-secret-value
    pre-shared-key: shared-key-secret-value
`
	credentialProxies, err := Parse([]byte(credentialYAML))
	if err != nil || len(credentialProxies) != 1 {
		t.Fatalf("parse credential variants: %#v, %v", credentialProxies, err)
	}
	for _, secret := range []string{"uuid-secret-value", "passwd-secret-value", "private-key-secret-value", "shared-key-secret-value"} {
		if got := redact.Text(secret); strings.Contains(got, secret) {
			t.Errorf("node credential %q was not registered: %q", secret, got)
		}
	}

	vmess := `{"v":"2","ps":"node-b","add":"example.com","port":"443","id":"123e4567-e89b-12d3-a456-426614174000","aid":"0","net":"tcp","type":"none","tls":""}`
	uri := "vmess://" + base64.StdEncoding.EncodeToString([]byte(vmess))
	for name, input := range map[string]string{
		"plain URI":       uri,
		"standard Base64": base64.StdEncoding.EncodeToString([]byte(uri)),
		"raw Base64":      base64.RawStdEncoding.EncodeToString([]byte(uri)),
		"URL Base64":      base64.URLEncoding.EncodeToString([]byte(uri)),
	} {
		t.Run(name, func(t *testing.T) {
			parsed, err := Parse([]byte(input))
			if err != nil || len(parsed) != 1 || parsed[0]["name"] != "node-b" {
				t.Fatalf("parse: proxies=%#v err=%v", parsed, err)
			}
		})
	}
	mixed, err := Parse([]byte(uri + "\nnot-a-supported-uri\nhttp://://bad"))
	if err != nil || len(mixed) != 1 || mixed[0]["name"] != "node-b" {
		t.Fatalf("mixed valid/invalid URI list: proxies=%#v err=%v", mixed, err)
	}
	for _, input := range []string{"", "not base64 or yaml", "proxies:\n  - [", "proxies: []", "proxies: {}", "proxies:\n  - name: missing-type"} {
		if _, err := Parse([]byte(input)); apperr.CodeOf(err) != apperr.InvalidRequest {
			t.Errorf("Parse(%q) error = %v", input, err)
		}
	}
}

func TestWriteProviderAtomicReplacementAndPermissions(t *testing.T) {
	dir := t.TempDir()
	initial := []map[string]any{{"name": "old", "type": "ss"}}
	if err := WriteProvider(dir, "sub_test", initial); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "sub_test.yaml")
	if err := WriteProvider(dir, "sub_test", []map[string]any{{"name": "new", "type": "ss"}}); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(body), "name: new") || strings.Contains(string(body), "name: old") {
		t.Fatalf("replacement = %q, %v", body, err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("provider mode = %v, %v", info.Mode(), err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("temporary files remain: %#v, %v", entries, err)
	}
	if err := WriteProvider(dir, "../escape", initial); apperr.CodeOf(err) != apperr.InvalidRequest {
		t.Fatalf("unsafe provider ID error = %v", err)
	}
	if err := WriteProvider(dir, "empty", nil); apperr.CodeOf(err) != apperr.InvalidRequest {
		t.Fatalf("empty provider error = %v", err)
	}
}
