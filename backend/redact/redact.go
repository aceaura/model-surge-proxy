// Package redact removes credentials and full URLs from text before it reaches
// logs, persistent error fields, or API responses.
package redact

import (
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
)

const placeholder = "***"

var (
	userinfoPattern    = regexp.MustCompile(`(?i)(://)[^/@\s]+@`)
	urlPattern         = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s<>"']+`)
	querySecretPattern = regexp.MustCompile(`(?i)((?:access_?token|refresh_?token|api[_-]?key|token|secret|password|passwd|pwd)=)[^&\s]+`)

	registry = struct {
		sync.RWMutex
		refs map[string]int
	}{refs: make(map[string]int)}
)

// Register adds a process-lifetime secret. Reference counting lets two
// resources with the same credential unregister independently. Very short
// strings are deliberately ignored: replacing one- or two-character values
// corrupts ordinary log text and offers no useful secret detection.
func Register(secret string) {
	if len(secret) < 4 {
		return
	}
	registry.Lock()
	registry.refs[secret]++
	registry.Unlock()
}

// Unregister releases one registration of secret.
func Unregister(secret string) {
	if len(secret) < 4 {
		return
	}
	registry.Lock()
	if count := registry.refs[secret]; count <= 1 {
		delete(registry.refs, secret)
	} else {
		registry.refs[secret] = count - 1
	}
	registry.Unlock()
}

// URL returns only scheme and host, never userinfo, path, query, or fragment.
func URL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func Error(err error, secrets ...string) string {
	if err == nil {
		return ""
	}
	return Text(err.Error(), secrets...)
}

// Text masks explicit and registered secrets, common query credentials, URL
// userinfo, and every absolute URL's path/query/fragment. The URL host remains
// useful for diagnostics while a complete subscription URL cannot escape.
func Text(text string, secrets ...string) string {
	registry.RLock()
	known := make(map[string]struct{}, len(registry.refs)+len(secrets))
	for secret := range registry.refs {
		addSecret(known, secret)
	}
	registry.RUnlock()
	for _, secret := range secrets {
		if len(secret) >= 4 {
			addSecret(known, secret)
		}
	}

	ordered := make([]string, 0, len(known))
	for secret := range known {
		ordered = append(ordered, secret)
	}
	sort.Slice(ordered, func(i, j int) bool { return len(ordered[i]) > len(ordered[j]) })
	redacted := text
	for _, secret := range ordered {
		redacted = strings.ReplaceAll(redacted, secret, placeholder)
	}
	redacted = userinfoPattern.ReplaceAllString(redacted, `${1}***@`)
	redacted = querySecretPattern.ReplaceAllString(redacted, `${1}***`)
	redacted = urlPattern.ReplaceAllStringFunc(redacted, func(raw string) string {
		if safe := URL(raw); safe != "" {
			return safe
		}
		return placeholder
	})
	return redacted
}

func addSecret(known map[string]struct{}, secret string) {
	if len(secret) < 4 {
		return
	}
	known[secret] = struct{}{}
	if u, err := url.Parse(secret); err == nil && u.Scheme != "" {
		if u.User != nil {
			if password, ok := u.User.Password(); ok {
				addSecret(known, password)
			}
		}
		if u.RawQuery != "" {
			known[u.RawQuery] = struct{}{}
		}
		for _, values := range u.Query() {
			for _, value := range values {
				addSecret(known, value)
			}
		}
	}
	for _, encoded := range []string{url.QueryEscape(secret), url.PathEscape(secret)} {
		if encoded != "" {
			known[encoded] = struct{}{}
		}
	}
}

// Compatibility aliases mirror the upstream helper names.
func RedactURL(raw string) string                      { return URL(raw) }
func RedactError(err error, secrets ...string) string  { return Error(err, secrets...) }
func RedactText(text string, secrets ...string) string { return Text(text, secrets...) }
