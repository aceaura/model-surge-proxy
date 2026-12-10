package redact

import (
	"errors"
	"strings"
	"testing"
)

func TestTextRedactsURLUserinfoQueryAndRegisteredSecret(t *testing.T) {
	secret := "p@ss:word-very-secret"
	Register(secret)
	defer Unregister(secret)
	input := "https://alice:" + secret + "@example.com/private?token=query-secret password=" + secret
	got := Text(input)
	for _, forbidden := range []string{secret, "query-secret", "/private", "alice:"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("redacted text %q still contains %q", got, forbidden)
		}
	}
	if !strings.Contains(got, "https://example.com") {
		t.Fatalf("safe URL host was not retained: %q", got)
	}
}

func TestTextRedactsEncodedSecretAndArbitraryURL(t *testing.T) {
	got := Text("fetch https://user:pass@sub.example/path/to/private?x=1 failed")
	if strings.Contains(got, "user") || strings.Contains(got, "pass") || strings.Contains(got, "private") || strings.Contains(got, "x=1") {
		t.Fatalf("URL was not redacted: %q", got)
	}
	if got != "fetch https://sub.example failed" {
		t.Fatalf("unexpected redaction: %q", got)
	}
}

func TestEmptyAndShortSecretsDoNotDamageText(t *testing.T) {
	Register("")
	Register("x")
	Register("ab")
	defer Unregister("x")
	defer Unregister("ab")
	const input = "a box contains x and ab"
	if got := Text(input, "", "x"); got != input {
		t.Fatalf("short secrets changed text: %q", got)
	}
}

func TestURLDerivedShortValuesDoNotDamageUnrelatedText(t *testing.T) {
	const subscriptionURL = "https://example.com/feed?x=1&code=ab"
	Register(subscriptionURL)
	defer Unregister(subscriptionURL)
	const input = "sequence 1 uses code ab"
	if got := Text(input); got != input {
		t.Fatalf("short URL values damaged unrelated text: %q", got)
	}
	if got := Text("fetch " + subscriptionURL); strings.Contains(got, "x=1") || strings.Contains(got, "code=ab") {
		t.Fatalf("full subscription URL was not redacted: %q", got)
	}
}

func TestRegisteredSecretReferenceCount(t *testing.T) {
	const secret = "shared-secret-value"
	Register(secret)
	Register(secret)
	Unregister(secret)
	if got := Text(secret); got != placeholder {
		t.Fatalf("first unregister removed shared secret: %q", got)
	}
	Unregister(secret)
	if got := Text(secret); got != secret {
		t.Fatalf("last unregister did not remove secret: %q", got)
	}
}

func TestErrorNilAndURL(t *testing.T) {
	if Error(nil) != "" || URL("not a url") != "" {
		t.Fatal("invalid empty results")
	}
	if got := Error(errors.New("https://u:p@example.com/a?token=b")); strings.Contains(got, "token") || strings.Contains(got, "u:p") {
		t.Fatalf("error leaked credentials: %q", got)
	}
}
