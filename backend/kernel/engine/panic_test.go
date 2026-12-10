package engine

import (
	"errors"
	"strings"
	"testing"

	"github.com/aceaura/model-surge-proxy/backend/redact"
	"github.com/aceaura/model-surge-proxy/backend/ringlog"
)

func TestSafeCallPreservesErrorsAndRedactsPanics(t *testing.T) {
	engine := &mihomoEngine{}
	injected := errors.New("ordinary error")
	if err := engine.safeCall(func() error { return injected }); !errors.Is(err, injected) {
		t.Fatalf("safeCall error = %v", err)
	}

	const secret = "panic-secret-7f6d2c"
	redact.Register(secret)
	defer redact.Unregister(secret)
	before := ringlog.LastSeq()
	err := engine.safeCall(func() error { panic(secret) })
	if !isKernelPanic(err) {
		t.Fatalf("panic error type = %T (%v)", err, err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("panic error leaked secret: %v", err)
	}
	entries, _ := ringlog.Query(before, ringlog.LevelError, ringlog.SourceKernel, 10)
	if len(entries) != 1 || !strings.Contains(entries[0].Msg, "kernel panic") || !strings.Contains(entries[0].Msg, "goroutine") {
		t.Fatalf("panic log entries = %#v", entries)
	}
	if strings.Contains(entries[0].Msg, secret) {
		t.Fatal("panic stack/log leaked secret")
	}
}

func TestSecretRegistryPreservesSharedCredential(t *testing.T) {
	const secret = "shared-egress-secret-93c1a7"
	engine := &mihomoEngine{}
	previous := map[string]int{secret: 2}
	next := map[string]int{secret: 1}
	engine.registerSecrets(previous)
	engine.secrets = previous
	engine.registerSecrets(next)
	engine.replaceSecretRegistry(next)
	defer engine.unregisterSecrets(engine.secrets)
	if redacted := redact.Text(secret); strings.Contains(redacted, secret) {
		t.Fatalf("remaining egress credential is no longer redacted: %q", redacted)
	}
}
