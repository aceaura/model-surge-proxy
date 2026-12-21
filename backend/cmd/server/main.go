// Command server assembles the proxy in dependency order: logs, config,
// database, embedded kernel, domain services, restore/sync, then HTTP.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/cache"
	"github.com/aceaura/model-surge-proxy/backend/config"
	"github.com/aceaura/model-surge-proxy/backend/egress"
	"github.com/aceaura/model-surge-proxy/backend/httpapi"
	"github.com/aceaura/model-surge-proxy/backend/kernel/engine"
	"github.com/aceaura/model-surge-proxy/backend/node"
	"github.com/aceaura/model-surge-proxy/backend/redact"
	"github.com/aceaura/model-surge-proxy/backend/ringlog"
	"github.com/aceaura/model-surge-proxy/backend/settings"
	"github.com/aceaura/model-surge-proxy/backend/store"
	"github.com/aceaura/model-surge-proxy/backend/subscription"
	"github.com/aceaura/model-surge-proxy/backend/usage"
)

const shutdownGrace = 10 * time.Second

func main() {
	ringlog.CaptureStdLog()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Getenv); err != nil {
		log.Printf("fatal: %s", redact.Error(err))
		os.Exit(1)
	}
}

func run(ctx context.Context, getenv config.Getenv) error {
	cfg, err := config.LoadFrom(getenv)
	if err != nil {
		return err
	}
	redact.Register(cfg.AdminKey)
	redact.Register(cfg.PGDSN)
	defer redact.Unregister(cfg.AdminKey)
	defer redact.Unregister(cfg.PGDSN)
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}
	if err := ringlog.AttachFile(cfg.LogFile); err != nil {
		return err
	}

	db, err := store.Open(ctx, cfg.PGDSN)
	if err != nil {
		return errors.New(redact.Error(err, cfg.PGDSN, cfg.AdminKey))
	}
	defer db.Close()
	var cacheBackend cache.Backend
	if cfg.RedisAddr != "" {
		cacheBackend = cache.NewRedis(cfg.RedisAddr)
	}
	cacheStore := cache.New(cacheBackend, cfg.CacheTTL)
	kernel, err := engine.NewMihomo(cfg.DataDir)
	if err != nil {
		return errors.New(redact.Error(err, cfg.AdminKey))
	}
	defer func() {
		if err := kernel.Close(); err != nil {
			ringlog.Push(ringlog.LevelWarn, "kernel", "close: "+redact.Error(err))
		}
	}()

	providerDir := filepath.Join(cfg.DataDir, "providers")
	settingsRepo := settings.NewRepo(db.Pool(), cacheStore)
	settingsService := settings.NewService(settingsRepo, cfg.TestURL, cfg.EgressPortMin, cfg.EgressPortMax)
	subscriptionRepo := subscription.NewRepo(db.Pool(), cacheStore)
	egressRepo := egress.NewRepo(db.Pool(), cacheStore)
	egressService := egress.NewService(egressRepo, subscriptionRepo, kernel, settingsService,
		cfg.EgressBind, providerDir)
	nodeService := node.NewService(kernel, egressService, settingsService)
	subscriptionService := subscription.NewService(subscriptionRepo, kernel, subscription.NewFetcher(), providerDir)
	subscriptionService.SetAfterChange(func(ctx context.Context, id string) error {
		if err := egressService.SubscriptionChanged(ctx, id); err != nil {
			return err
		}
		if err := nodeService.Refresh(id); err != nil {
			// A deleted subscription no longer has a provider. Its node page is
			// gone with it, so this is not a reconciliation failure.
			ringlog.Push(ringlog.LevelInfo, "node", "catalog unavailable after change: "+redact.Error(err))
		}
		return nil
	})

	if err := egressService.Restore(ctx); err != nil {
		if apperr.Is(err, apperr.StorageError) {
			return errors.New(redact.Error(err))
		}
		ringlog.Push(ringlog.LevelWarn, "egress", "restore listeners: "+redact.Error(err))
	}
	if err := subscriptionService.Restore(ctx); err != nil {
		ringlog.Push(ringlog.LevelWarn, "subscription", "restore providers: "+redact.Error(err))
	}
	syncCtx, cancelSync := context.WithCancel(ctx)
	defer cancelSync()
	syncDone := make(chan struct{})
	go func() {
		defer close(syncDone)
		subscriptionService.RunSync(syncCtx)
	}()
	usageRepo := usage.NewRepo(db.Pool())
	usageSampler := usage.NewSampler(usageRepo)
	usageDone := make(chan struct{})
	go func() {
		defer close(usageDone)
		usageSampler.Run(syncCtx)
	}()

	handler := httpapi.NewServer(httpapi.Deps{AdminKey: cfg.AdminKey, CORSOrigins: cfg.CORSOrigins, Kernel: kernel,
		Subscriptions: subscriptionService, Nodes: nodeService, Egresses: egressService, Settings: settingsService,
		Usage: usageRepo})
	server := &http.Server{Addr: cfg.Listen, Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	serverErrors := make(chan error, 1)
	go func() {
		ringlog.Push(ringlog.LevelInfo, "http", "listening on "+cfg.Listen)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrors <- err
		}
	}()

	select {
	case err := <-serverErrors:
		return redactedInternal("HTTP listener", err, cfg.AdminKey)
	case <-ctx.Done():
		cancelSync()
		grace, cancel := context.WithTimeout(context.Background(), shutdownGrace)
		defer cancel()
		shutdownErr := server.Shutdown(grace)
		if syncErr := waitForSync(grace, syncDone); shutdownErr == nil {
			shutdownErr = syncErr
		}
		if usageErr := waitForSync(grace, usageDone); shutdownErr == nil {
			shutdownErr = usageErr
		}
		if shutdownErr != nil {
			_ = server.Close()
			return redactedInternal("graceful shutdown", shutdownErr, cfg.AdminKey)
		}
		return nil
	}
}

func waitForSync(ctx context.Context, done <-chan struct{}) error {
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func redactedInternal(operation string, err error, secrets ...string) error {
	return errors.New(operation + ": " + redact.Error(err, secrets...))
}
