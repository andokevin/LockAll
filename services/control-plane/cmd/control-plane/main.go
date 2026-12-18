// Commande control-plane : le cerveau de Fanalahidy (tenants, zones, rôles).
//
//	control-plane            démarre l'API (applique les migrations si CP_AUTO_MIGRATE=true)
//	control-plane migrate up|down
//	control-plane healthcheck   (utilisé par le healthcheck Docker : l'image n'a pas de shell)
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/andokevin/lockall/internal/config"
	"github.com/andokevin/lockall/internal/db"
	"github.com/andokevin/lockall/internal/idp/authentik"
	"github.com/andokevin/lockall/services/control-plane/internal/api"
	"github.com/andokevin/lockall/services/control-plane/internal/idpsync"
)

type cfg struct {
	Addr            string
	DatabaseURL     string
	MigrateURL      string
	AutoMigrate     bool
	DevToken        string
	ShutdownTimeout time.Duration

	IDPProvider           string // authentik | none
	AuthentikURL          string
	AuthentikPublicURL    string
	AuthentikToken        string
	AuthentikBrandSuffix  string
	AuthentikAppPasswords bool
	OIDCRedirectURIs      []string
	IDPSyncInterval       time.Duration
}

func load() (cfg, error) {
	var l config.Loader
	c := cfg{
		Addr:            l.String("CP_ADDR", ":8080"),
		DatabaseURL:     l.Required("DATABASE_URL"),
		MigrateURL:      l.String("MIGRATE_DATABASE_URL", ""),
		AutoMigrate:     l.Bool("CP_AUTO_MIGRATE", false),
		DevToken:        l.Required("CP_DEV_ADMIN_TOKEN"),
		ShutdownTimeout: l.Duration("CP_SHUTDOWN_TIMEOUT", 15*time.Second),

		IDPProvider:           l.String("IDP_PROVIDER", "none"),
		AuthentikURL:          l.String("AUTHENTIK_URL", ""),
		AuthentikPublicURL:    l.String("AUTHENTIK_PUBLIC_URL", ""),
		AuthentikToken:        l.String("AUTHENTIK_TOKEN", ""),
		AuthentikBrandSuffix:  l.String("AUTHENTIK_BRAND_DOMAIN_SUFFIX", "authentik.localhost"),
		AuthentikAppPasswords: l.Bool("AUTHENTIK_ALLOW_APP_PASSWORDS", false),
		OIDCRedirectURIs:      strings.Split(l.String("OIDC_REDIRECT_URIS", "http://localhost:8085/callback"), ","),
		IDPSyncInterval:       l.Duration("IDP_SYNC_INTERVAL", time.Second),
	}
	l.Check(c.IDPProvider == "none" || c.IDPProvider == "authentik", "IDP_PROVIDER must be none or authentik")
	l.Check(c.IDPProvider != "authentik" || (c.AuthentikURL != "" && c.AuthentikToken != ""),
		"AUTHENTIK_URL and AUTHENTIK_TOKEN are required when IDP_PROVIDER=authentik")
	l.Check(len(c.DevToken) >= 32, "CP_DEV_ADMIN_TOKEN must be at least 32 characters")
	l.Check(!c.AutoMigrate || c.MigrateURL != "", "MIGRATE_DATABASE_URL is required when CP_AUTO_MIGRATE=true")
	return c, l.Err()
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(os.Args[1:]); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if len(args) > 0 && args[0] == "healthcheck" {
		return healthcheck(ctx)
	}
	if len(args) > 0 && args[0] == "migrate" {
		dsn := os.Getenv("MIGRATE_DATABASE_URL")
		if dsn == "" {
			return errors.New("MIGRATE_DATABASE_URL is required")
		}
		switch {
		case len(args) > 1 && args[1] == "down":
			return db.MigrateDown(ctx, dsn)
		case len(args) == 1 || args[1] == "up":
			return db.Migrate(ctx, dsn)
		default:
			return fmt.Errorf("unknown migrate command %q", args[1])
		}
	}

	c, err := load()
	if err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}
	if c.AutoMigrate {
		if err := db.Migrate(ctx, c.MigrateURL); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
		slog.Info("migrations applied")
	}
	pool, err := db.Open(ctx, c.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if c.IDPProvider == "authentik" {
		adapter, err := authentik.New(authentik.Config{
			URL: c.AuthentikURL, PublicURL: c.AuthentikPublicURL, Token: c.AuthentikToken,
			BrandDomainSuffix: c.AuthentikBrandSuffix, AllowAppPasswords: c.AuthentikAppPasswords,
		})
		if err != nil {
			return err
		}
		if c.AuthentikAppPasswords {
			slog.Warn("AUTHENTIK_ALLOW_APP_PASSWORDS=true: client_credentials with app passwords is enabled (development only)")
		}
		worker := &idpsync.Worker{Pool: pool, Adapter: adapter, RedirectURIs: c.OIDCRedirectURIs, Interval: c.IDPSyncInterval}
		go worker.Run(ctx)
		slog.Info("idp sync worker started", "provider", "authentik", "url", c.AuthentikURL)
	} else {
		slog.Warn("IDP_PROVIDER=none: tenants are not provisioned in any IdP, OIDC logins are unavailable")
	}

	srv := &http.Server{
		Addr:              c.Addr,
		Handler:           api.New(pool, c.DevToken).Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
	errCh := make(chan error, 1)
	go func() {
		slog.Info("control plane listening", "addr", c.Addr)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		slog.Info("shutting down")
		sctx, cancel := context.WithTimeout(context.Background(), c.ShutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(sctx); err != nil {
			return fmt.Errorf("graceful shutdown: %w", err)
		}
		slog.Info("stopped cleanly")
	}
	return nil
}

func healthcheck(ctx context.Context) error {
	addr := os.Getenv("CP_ADDR")
	if addr == "" || addr[0] == ':' {
		addr = "127.0.0.1" + addr
		if addr == "127.0.0.1" {
			addr += ":8080"
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	// addr vient de notre propre configuration (CP_ADDR), jamais d'une requête.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/healthz", nil) //nolint:gosec // G704 : cible locale fixe
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req) //nolint:gosec // G704 : cible locale fixe
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz returned %d", res.StatusCode)
	}
	return nil
}
