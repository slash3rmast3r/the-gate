// Copyright (c) 2026-2027 Carlo Savino — info@savinocarlo.it — www.savinocarlo.it
// SPDX-License-Identifier: LicenseRef-TheGate-EULA

package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/overthecloud/the-gate/internal/api"
	"github.com/overthecloud/the-gate/internal/config"
	"github.com/overthecloud/the-gate/internal/errorpages"
	"github.com/overthecloud/the-gate/internal/settings"
	"github.com/overthecloud/the-gate/internal/store"
	"github.com/overthecloud/the-gate/internal/traefiksync"
)

func main() {
	cfg := config.FromEnv()
	db, err := store.Open(cfg.DBURL)
	if err != nil {
		log.Fatalf("db: %v", err)
	}
	if err := store.Migrate(db); err != nil {
		log.Fatalf("migrate: %v", err)
	}
	if err := store.EnsureAdmin(db, cfg.AdminUser, cfg.AdminPassword); err != nil {
		log.Fatalf("admin: %v", err)
	}
	if err := settings.EnsureDefaults(db, cfg.AutoUpdateProtections, cfg.AutoUpdateHours, 7); err != nil {
		log.Fatalf("settings: %v", err)
	}
	_ = errorpages.RenderAll(cfg.ErrorPagesDir, settings.LoadOps(db).ErrorTipMessage)

	syncer := traefiksync.New(cfg.TraefikDynamicDir, cfg.BouncerKey, cfg.AuthentikForwardURL)
	if err := syncer.WriteBaseMiddlewares(); err != nil {
		log.Fatalf("middlewares: %v", err)
	}
	apps, err := store.ListApplications(db)
	if err != nil {
		log.Fatalf("list apps: %v", err)
	}
	groups, _ := store.ListIPGroups(db)
	if err := syncer.SyncApplications(apps, groups); err != nil {
		log.Fatalf("sync apps: %v", err)
	}

	r := api.NewRouter(cfg, db, syncer)
	log.Printf("The Gate API listening on %s (auth_mode=%s oidc=%v trusted_proxies=%v)",
		cfg.Listen, cfg.AuthMode, cfg.OIDCEnabled(), cfg.TrustedProxies)

	// Explicit timeouts: gin's Run() uses a bare ListenAndServe with none, so a
	// slow-header client could hold connections open indefinitely. WriteTimeout
	// stays unset because /api/backup streams a ZIP and the CRS update can run
	// for minutes; ReadHeaderTimeout is what actually stops Slowloris.
	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           r,
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Println(err)
			os.Exit(1)
		}
	}()

	// Graceful shutdown so in-flight Traefik forwardAuth calls and backup
	// downloads are not cut off mid-response on redeploy.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	log.Println("shutting down")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("shutdown: %v", err)
	}
}
