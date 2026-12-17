// Package db fournit l'accès PostgreSQL de Fanalahidy : pool pgx, migrations,
// et surtout WithTenantTx, la seule façon d'exécuter une requête sur des
// données d'un tenant (Row-Level Security, voir docs/adr/0002).
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/andokevin/lockall/migrations"
)

// Open crée un pool et vérifie la connexion.
func Open(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return pool, nil
}

// Migrate applique les migrations embarquées avec le rôle propriétaire du
// schéma (fanalahidy_migrator). L'application, elle, n'utilise jamais ce rôle.
func Migrate(ctx context.Context, dsn string) error {
	return runGoose(ctx, dsn, func(sqlDB *sql.DB) error { return goose.UpContext(ctx, sqlDB, ".") })
}

// MigrateDown annule la dernière migration.
func MigrateDown(ctx context.Context, dsn string) error {
	return runGoose(ctx, dsn, func(sqlDB *sql.DB) error { return goose.DownContext(ctx, sqlDB, ".") })
}

func runGoose(ctx context.Context, dsn string, fn func(*sql.DB) error) error {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return fmt.Errorf("parse migrate url: %w", err)
	}
	sqlDB := stdlib.OpenDB(*cfg)
	defer sqlDB.Close()
	if err := sqlDB.PingContext(ctx); err != nil {
		return fmt.Errorf("ping migrate database: %w", err)
	}
	goose.SetBaseFS(migrations.FS)
	goose.SetLogger(goose.NopLogger())
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	return fn(sqlDB)
}

type ctxKey int

const tenantKey ctxKey = iota

// WithTenant attache l'identifiant du tenant courant au contexte.
func WithTenant(ctx context.Context, tenantID uuid.UUID) context.Context {
	return context.WithValue(ctx, tenantKey, tenantID)
}

// TenantFrom renvoie le tenant courant, s'il y en a un.
func TenantFrom(ctx context.Context) (uuid.UUID, bool) {
	id, ok := ctx.Value(tenantKey).(uuid.UUID)
	return id, ok && id != uuid.Nil
}

// ErrNoTenant signale un accès aux données sans tenant dans le contexte.
var ErrNoTenant = errors.New("db: no tenant in context")

// Querier est l'interface commune à pgx.Tx et au pool.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// WithTenantTx ouvre une transaction, positionne app.tenant_id avec
// set_config(..., true) — l'équivalent de SET LOCAL, limité à la transaction,
// donc sans fuite d'un tenant à l'autre via le pool — puis exécute fn.
// Toutes les politiques RLS lisent cette variable.
func WithTenantTx(ctx context.Context, pool *pgxpool.Pool, fn func(tx pgx.Tx) error) error {
	tenantID, ok := TenantFrom(ctx)
	if !ok {
		return ErrNoTenant
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", tenantID.String()); err != nil {
			return fmt.Errorf("set tenant: %w", err)
		}
		return fn(tx)
	})
}

// Codes d'erreur PostgreSQL utiles.
const (
	codeUniqueViolation     = "23505"
	codeForeignKeyViolation = "23503"
	codeCheckViolation      = "23514"
	codeInsufficientPriv    = "42501"
)

func pgCode(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

// IsUniqueViolation indique une violation de contrainte d'unicité.
func IsUniqueViolation(err error) bool { return pgCode(err) == codeUniqueViolation }

// IsForeignKeyViolation indique une référence vers une ligne absente
// (ou invisible : RLS masque les lignes des autres tenants).
func IsForeignKeyViolation(err error) bool { return pgCode(err) == codeForeignKeyViolation }

// IsCheckViolation indique une contrainte CHECK violée.
func IsCheckViolation(err error) bool { return pgCode(err) == codeCheckViolation }

// IsRLSViolation indique une ligne refusée par une politique WITH CHECK.
func IsRLSViolation(err error) bool { return pgCode(err) == codeInsufficientPriv }

// IsNoRows indique qu'aucune ligne n'a été trouvée.
func IsNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }
