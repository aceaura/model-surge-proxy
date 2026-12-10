package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestRunRejectsMissingRequiredConfigBeforeNetworkAccess(t *testing.T) {
	values := map[string]string{
		"MSP_PG_DSN":    "postgres://user:database-secret@example.com/private",
		"MSP_ADMIN_KEY": "management-secret",
	}
	getenv := func(key string) string { return values[key] }
	delete(values, "MSP_PG_DSN")
	err := run(context.Background(), getenv)
	if err == nil || !strings.Contains(err.Error(), "MSP_PG_DSN") {
		t.Fatalf("missing DSN error = %v", err)
	}
	for _, secret := range []string{"database-secret", "management-secret", "example.com/private"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("configuration secret %q leaked: %v", secret, err)
		}
	}
	if shutdownGrace != 10*time.Second {
		t.Fatalf("shutdown grace = %v", shutdownGrace)
	}
}

func TestMainProcessHelper(t *testing.T) {
	if os.Getenv("MSP_MAIN_PROCESS_HELPER") != "1" {
		return
	}
	main()
}

func TestMainMissingConfigExitsNonzeroWithoutSecrets(t *testing.T) {
	command := exec.Command(os.Args[0], "-test.run=^TestMainProcessHelper$")
	command.Env = append(os.Environ(), "MSP_MAIN_PROCESS_HELPER=1", "MSP_PG_DSN=", "MSP_ADMIN_KEY=management-secret")
	output, err := command.CombinedOutput()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
		t.Fatalf("main exit = %v, output=%s", err, output)
	}
	if strings.Contains(string(output), "management-secret") || !strings.Contains(string(output), "MSP_PG_DSN") {
		t.Fatalf("main error output = %s", output)
	}
}

func TestWaitForSyncHonorsCompletionAndGraceDeadline(t *testing.T) {
	done := make(chan struct{})
	close(done)
	if err := waitForSync(context.Background(), done); err != nil {
		t.Fatalf("completed sync wait = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := waitForSync(ctx, make(chan struct{})); !errors.Is(err, context.Canceled) {
		t.Fatalf("expired sync wait = %v", err)
	}
}

func TestRedactedInternal(t *testing.T) {
	err := redactedInternal("operation", errors.New("failed with management-secret"), "management-secret")
	if strings.Contains(err.Error(), "management-secret") || !strings.Contains(err.Error(), "operation") {
		t.Fatalf("redacted internal error = %q", err)
	}
}
