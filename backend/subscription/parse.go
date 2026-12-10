package subscription

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/kernel/common/convert"
	"github.com/aceaura/model-surge-proxy/backend/redact"
)

// Parse accepts Clash YAML, a Base64-encoded URI list, or a plain URI list and
// returns the provider's proxies array. Invalid mixed URI lines are ignored by
// Mihomo's converter; a subscription with no usable node is rejected.
func Parse(data []byte) ([]map[string]any, error) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return nil, apperr.New(apperr.InvalidRequest, "subscription contains no nodes")
	}
	var document map[string]any
	if err := yaml.Unmarshal(data, &document); err == nil {
		if raw, exists := document["proxies"]; exists {
			proxies, err := normalizeProxies(raw)
			if err != nil {
				return nil, err
			}
			registerProxySecrets(proxies)
			return proxies, nil
		}
	}

	decoded := data
	if !looksLikeURIList(data) {
		var err error
		decoded, err = decodeBase64(data)
		if err != nil {
			return nil, apperr.New(apperr.InvalidRequest, "subscription is neither Clash YAML nor a Base64 URI list")
		}
	}
	proxies, err := convert.ConvertsV2Ray(decoded)
	if err != nil || len(proxies) == 0 {
		return nil, apperr.New(apperr.InvalidRequest, "subscription contains no supported nodes")
	}
	proxies, err = normalizeProxies(proxies)
	if err != nil {
		return nil, err
	}
	registerProxySecrets(proxies)
	return proxies, nil
}

func normalizeProxies(raw any) ([]map[string]any, error) {
	items, ok := raw.([]any)
	if !ok {
		// ConvertsV2Ray already returns the desired concrete slice.
		if proxies, ok := raw.([]map[string]any); ok {
			items = make([]any, len(proxies))
			for i := range proxies {
				items[i] = proxies[i]
			}
		} else {
			return nil, apperr.New(apperr.InvalidRequest, "subscription proxies must be a list")
		}
	}
	proxies := make([]map[string]any, 0, len(items))
	for _, item := range items {
		proxy, ok := item.(map[string]any)
		if !ok {
			return nil, apperr.New(apperr.InvalidRequest, "subscription contains a non-object proxy")
		}
		name, nameOK := proxy["name"].(string)
		typeName, typeOK := proxy["type"].(string)
		if !nameOK || strings.TrimSpace(name) == "" || !typeOK || strings.TrimSpace(typeName) == "" {
			return nil, apperr.New(apperr.InvalidRequest, "every subscription proxy requires name and type")
		}
		proxies = append(proxies, proxy)
	}
	if len(proxies) == 0 {
		return nil, apperr.New(apperr.InvalidRequest, "subscription contains no nodes")
	}
	return proxies, nil
}

func looksLikeURIList(data []byte) bool {
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && strings.Contains(line, "://") {
			return true
		}
	}
	return false
}

func decodeBase64(data []byte) ([]byte, error) {
	compact := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, string(data))
	encodings := []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding}
	for _, encoding := range encodings {
		if decoded, err := encoding.DecodeString(compact); err == nil {
			return decoded, nil
		}
	}
	return nil, errors.New("invalid base64")
}

// WriteProvider atomically replaces a provider snapshot with mode 0600.
func WriteProvider(dir, id string, proxies []map[string]any) error {
	if len(proxies) == 0 {
		return apperr.New(apperr.InvalidRequest, "subscription contains no nodes")
	}
	if id == "" || strings.ContainsAny(id, "/\\?#@ \t\r\n") {
		return apperr.New(apperr.InvalidRequest, "subscription_id: 无效")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create provider directory: %w", err)
	}
	data, err := yaml.Marshal(map[string]any{"proxies": proxies})
	if err != nil {
		return fmt.Errorf("encode provider snapshot: %w", err)
	}
	temporary, err := os.CreateTemp(dir, "."+id+"-*.tmp")
	if err != nil {
		return fmt.Errorf("create provider temporary file: %w", err)
	}
	temporaryName := temporary.Name()
	defer os.Remove(temporaryName)
	if err := temporary.Chmod(0o600); err != nil {
		temporary.Close()
		return fmt.Errorf("protect provider snapshot: %w", err)
	}
	if _, err := temporary.Write(data); err != nil {
		temporary.Close()
		return fmt.Errorf("write provider snapshot: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return fmt.Errorf("sync provider snapshot: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close provider snapshot: %w", err)
	}
	path := filepath.Join(dir, id+".yaml")
	if err := os.Rename(temporaryName, path); err != nil {
		return fmt.Errorf("replace provider snapshot: %w", err)
	}
	return nil
}

// restoreProviderSnapshot uses the same atomic replacement path as a normal
// refresh. It takes already-encoded YAML so a rollback cannot alter the old
// provider through a second marshal operation.
func restoreProviderSnapshot(dir, id string, data []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create provider directory: %w", err)
	}
	temporary, err := os.CreateTemp(dir, "."+id+"-*.tmp")
	if err != nil {
		return fmt.Errorf("create provider rollback file: %w", err)
	}
	temporaryName := temporary.Name()
	defer os.Remove(temporaryName)
	if err := temporary.Chmod(0o600); err != nil {
		temporary.Close()
		return fmt.Errorf("protect provider rollback file: %w", err)
	}
	if _, err := temporary.Write(data); err != nil {
		temporary.Close()
		return fmt.Errorf("write provider rollback file: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return fmt.Errorf("sync provider rollback file: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close provider rollback file: %w", err)
	}
	if err := os.Rename(temporaryName, filepath.Join(dir, id+".yaml")); err != nil {
		return fmt.Errorf("restore provider snapshot: %w", err)
	}
	return nil
}

func registerProxySecrets(proxies []map[string]any) {
	for _, proxy := range proxies {
		registerSecretValues(proxy)
	}
}

func registerSecretValues(value any) {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			lower := strings.ToLower(key)
			if text, ok := child.(string); ok && (strings.Contains(lower, "password") || strings.Contains(lower, "passwd") ||
				strings.Contains(lower, "token") || strings.Contains(lower, "secret") || strings.Contains(lower, "private-key") ||
				lower == "uuid" || lower == "auth" || lower == "auth_str" || lower == "pre-shared-key") {
				redact.Register(text)
			}
			registerSecretValues(child)
		}
	case []any:
		for _, child := range typed {
			registerSecretValues(child)
		}
	}
}
