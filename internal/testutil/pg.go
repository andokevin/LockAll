// Package testutil fournit un PostgreSQL de test isolé : une base neuve par
// appel, migrée avec le rôle propriétaire, et un pool connecté avec le rôle
// applicatif soumis à la RLS — exactement comme en production.
//
// Source du serveur, par ordre de préférence :
//  1. TEST_DATABASE_URL (DSN superuser, ex. service PostgreSQL de la CI) ;
//  2. testcontainers-go (Docker requis) ;
//  3. sinon le test est ignoré (t.Skip) avec un message explicite.
package testutil

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/andokevin/lockall/internal/db"
)

// Mots de passe des rôles de test (jamais utilisés hors des tests).
const (
	MigratorPassword = "migrator-test-only" //nolint:gosec // G101 : mot de passe jetable de base de test
	AppPassword      = "app-test-only"
)

// DB décrit une base de test prête à l'emploi.
type DB struct {
	App         *pgxpool.Pool // rôle fanalahidy_app (RLS appliquée)
	AppDSN      string
	MigratorDSN string
	AdminDSN    string // superuser, pour les vérifications de catalogue
}

var (
	serverOnce sync.Once
	serverDSN  string
	serverErr  error
)

func adminServerDSN() (string, error) {
	serverOnce.Do(func() {
		if dsn := os.Getenv("TEST_DATABASE_URL"); dsn != "" {
			serverDSN = dsn
			return
		}
		ctx := context.Background()
		c, err := tcpostgres.Run(ctx, "postgres:16-alpine",
			tcpostgres.WithDatabase("postgres"),
			tcpostgres.WithUsername("postgres"),
			tcpostgres.WithPassword("postgres"),
			testcontainers.WithWaitStrategy(wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).WithStartupTimeout(60*time.Second)),
		)
		if err != nil {
			serverErr = fmt.Errorf("no TEST_DATABASE_URL and testcontainers failed: %w", err)
			return
		}
		// Le conteneur est arrêté par Ryuk à la fin du processus de test.
		serverDSN, serverErr = c.ConnectionString(ctx, "sslmode=disable")
	})
	return serverDSN, serverErr
}

func ignoreDuplicate(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "42710" || pgErr.Code == "23505") {
		return nil
	}
	return err
}

func withUser(dsn, user, password, database string) string {
	u, _ := url.Parse(dsn)
	u.User = url.UserPassword(user, password)
	u.Path = "/" + database
	return u.String()
}

// NewDB crée une base de test migrée. Elle est supprimée à la fin du test.
func NewDB(t testing.TB) *DB {
	t.Helper()
	admin, err := adminServerDSN()
	if err != nil {
		t.Skipf("PostgreSQL de test indisponible : %v (définir TEST_DATABASE_URL ou lancer Docker)", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatalf("connect admin: %v", err)
	}
	defer conn.Close(ctx)

	stmts := []string{
		fmt.Sprintf("CREATE ROLE fanalahidy_migrator LOGIN PASSWORD '%s'", MigratorPassword),
		fmt.Sprintf("CREATE ROLE fanalahidy_app LOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE PASSWORD '%s'", AppPassword),
	}
	for _, s := range stmts {
		if _, err := conn.Exec(ctx, s); ignoreDuplicate(err) != nil {
			t.Fatalf("create role: %v", err)
		}
	}

	var b [6]byte
	_, _ = rand.Read(b[:])
	name := "fanalahidy_test_" + hex.EncodeToString(b[:])
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+name+" OWNER fanalahidy_migrator"); err != nil {
		t.Fatalf("create database: %v", err)
	}

	d := &DB{
		AppDSN:      withUser(admin, "fanalahidy_app", AppPassword, name),
		MigratorDSN: withUser(admin, "fanalahidy_migrator", MigratorPassword, name),
	}
	u, _ := url.Parse(admin)
	u.Path = "/" + name
	d.AdminDSN = u.String()

	if err := db.Migrate(ctx, d.MigratorDSN); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	d.App, err = db.Open(ctx, d.AppDSN)
	if err != nil {
		t.Fatalf("open app pool: %v", err)
	}

	t.Cleanup(func() {
		d.App.Close()
		cctx, ccancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer ccancel()
		c, err := pgx.Connect(cctx, admin)
		if err != nil {
			return
		}
		defer c.Close(cctx)
		_, _ = c.Exec(cctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	})
	return d
}
