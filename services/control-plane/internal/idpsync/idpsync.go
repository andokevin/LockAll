// Package idpsync projette le control plane dans l'IdP : il traite l'outbox
// (provisionnement des tenants, synchronisation des utilisateurs et de leurs
// Zone Claims) avec reprise sur erreur et backoff exponentiel.
package idpsync

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/andokevin/lockall/internal/db"
	"github.com/andokevin/lockall/internal/idp"
	"github.com/andokevin/lockall/services/control-plane/internal/outbox"
)

// MaxZoneClaims limite la taille du jeton. Au-delà, le claim est tronqué et
// marqué zones_truncated : les services devront interroger le PDP (M3).
const MaxZoneClaims = 50

// ComputeClaims calcule les Zone Claims d'un utilisateur à partir de ses
// affectations actives. Doit être appelé dans une transaction de tenant.
func ComputeClaims(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (idp.Claims, error) {
	var c idp.Claims
	var status string
	err := tx.QueryRow(ctx, `
		SELECT u.tenant_id, t.slug, u.id, u.rights_version, u.status
		FROM users u JOIN tenants t ON t.id = u.tenant_id WHERE u.id = $1`, userID).
		Scan(&c.TenantID, &c.TenantSlug, &c.UserID, &c.RightsVersion, &status)
	if err != nil {
		return c, err
	}
	c.Zones = []idp.ZoneClaim{}
	if status != "active" {
		return c, nil // aucun droit pour un compte non actif
	}
	rows, err := tx.Query(ctx, `
		SELECT z.id, z.path::text, a.inherit, array_agg(DISTINCT r.key ORDER BY r.key)
		FROM role_assignments a
		JOIN roles r ON r.id = a.role_id
		JOIN zones z ON z.id = a.zone_id
		WHERE a.user_id = $1
		  AND a.valid_from <= now() AND (a.valid_to IS NULL OR a.valid_to > now())
		GROUP BY z.id, z.path, a.inherit
		ORDER BY nlevel(z.path), z.path, a.inherit DESC
		LIMIT $2`, userID, MaxZoneClaims+1)
	if err != nil {
		return c, err
	}
	defer rows.Close()
	for rows.Next() {
		var z idp.ZoneClaim
		if err := rows.Scan(&z.ZoneID, &z.Path, &z.Inherit, &z.Roles); err != nil {
			return c, err
		}
		c.Zones = append(c.Zones, z)
	}
	if len(c.Zones) > MaxZoneClaims {
		c.Zones = c.Zones[:MaxZoneClaims]
		c.ZonesTruncated = true
	}
	return c, rows.Err()
}

// Worker traite l'outbox.
type Worker struct {
	Pool         *pgxpool.Pool
	Adapter      idp.Adapter
	RedirectURIs []string
	Interval     time.Duration
	Batch        int
	MaxAttempts  int
	Log          *slog.Logger
}

func (w *Worker) defaults() {
	if w.Interval == 0 {
		w.Interval = time.Second
	}
	if w.Batch == 0 {
		w.Batch = 20
	}
	if w.MaxAttempts == 0 {
		w.MaxAttempts = 20
	}
	if w.Log == nil {
		w.Log = slog.Default()
	}
}

// Run traite l'outbox jusqu'à l'annulation du contexte.
func (w *Worker) Run(ctx context.Context) {
	w.defaults()
	t := time.NewTicker(w.Interval)
	defer t.Stop()
	for {
		for {
			n, err := w.ProcessBatch(ctx)
			if err != nil && ctx.Err() == nil {
				w.Log.Error("idp sync batch failed", "err", err)
			}
			if n < w.Batch {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

type job struct {
	ID          int64
	TenantID    uuid.UUID
	Kind        string
	AggregateID uuid.UUID
	Attempts    int
}

// errRetryLater signale une dépendance pas encore prête (ex. tenant en cours
// de provisionnement) : on réessaie sans le compter comme une panne.
var errRetryLater = errors.New("dependency not ready")

// ProcessBatch réserve et traite un lot d'événements. Renvoie le nombre traité.
func (w *Worker) ProcessBatch(ctx context.Context) (int, error) {
	w.defaults()
	claimedAt := time.Now()
	// Réservation courte : les appels réseau à l'IdP ont lieu hors transaction.
	rows, err := w.Pool.Query(ctx, `
		UPDATE idp_outbox SET locked_until = now() + interval '2 minutes', attempts = attempts + 1
		WHERE id IN (
			SELECT id FROM idp_outbox
			WHERE processed_at IS NULL AND not_before <= now()
			  AND (locked_until IS NULL OR locked_until < now())
			ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED)
		RETURNING id, tenant_id, kind, aggregate_id, attempts`, w.Batch)
	if err != nil {
		return 0, err
	}
	jobs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[job])
	if err != nil {
		return 0, err
	}
	for _, j := range jobs {
		err := w.process(ctx, j)
		switch {
		case err == nil:
			// Les événements identiques plus anciens sont couverts par ce traitement.
			_, err = w.Pool.Exec(ctx, `
				UPDATE idp_outbox SET processed_at = now(), locked_until = NULL, last_error = NULL
				WHERE id = $1 OR (aggregate_id = $2 AND kind = $3 AND processed_at IS NULL
				                  AND not_before <= $4 AND id < $1)`, j.ID, j.AggregateID, j.Kind, claimedAt)
		case errors.Is(err, errRetryLater):
			_, err = w.Pool.Exec(ctx, `
				UPDATE idp_outbox SET locked_until = NULL, attempts = attempts - 1, not_before = now() + interval '2 seconds'
				WHERE id = $1`, j.ID)
		default:
			w.Log.Warn("idp sync failed", "kind", j.Kind, "aggregate", j.AggregateID, "attempt", j.Attempts, "err", err)
			err = w.fail(ctx, j, err)
		}
		if err != nil {
			return len(jobs), err
		}
	}
	return len(jobs), nil
}

func backoff(attempt int) time.Duration {
	d := time.Second << min(attempt, 9) // 2 s, 4 s … plafonné à ~8,5 min
	return min(d, 5*time.Minute)
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func (w *Worker) fail(ctx context.Context, j job, cause error) error {
	msg := truncate(cause.Error(), 500)
	if j.Attempts >= w.MaxAttempts {
		// Lettre morte : on arrête de réessayer, l'erreur reste visible.
		msg = "abandoned after " + fmt.Sprint(j.Attempts) + " attempts: " + msg
		_, err := w.Pool.Exec(ctx, `UPDATE idp_outbox SET processed_at = now(), locked_until = NULL, last_error = $2 WHERE id = $1`, j.ID, msg)
		return err
	}
	_, err := w.Pool.Exec(ctx, `
		UPDATE idp_outbox SET locked_until = NULL, last_error = $2, not_before = now() + $3::interval
		WHERE id = $1`, j.ID, msg, fmt.Sprintf("%d milliseconds", backoff(j.Attempts).Milliseconds()))
	if err == nil && j.Kind == outbox.KindTenantProvision {
		_, err = w.Pool.Exec(ctx, `UPDATE tenants SET idp_status = 'failed', idp_error = $2 WHERE id = $1 AND idp_status <> 'ready'`, j.TenantID, msg)
	}
	return err
}

func (w *Worker) process(ctx context.Context, j job) error {
	switch j.Kind {
	case outbox.KindTenantProvision:
		return w.provisionTenant(ctx, j.TenantID)
	case outbox.KindUserExpire:
		if err := db.WithTenantTx(db.WithTenant(ctx, j.TenantID), w.Pool, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE users SET rights_version = rights_version + 1 WHERE id = $1`, j.AggregateID)
			return err
		}); err != nil {
			return err
		}
		return w.syncUser(ctx, j.TenantID, j.AggregateID)
	case outbox.KindUserSync:
		return w.syncUser(ctx, j.TenantID, j.AggregateID)
	default:
		return fmt.Errorf("unknown outbox kind %q", j.Kind)
	}
}

func (w *Worker) provisionTenant(ctx context.Context, tenantID uuid.UUID) error {
	var spec idp.TenantSpec
	var branding struct {
		Title, LogoURL, PrimaryColor *string
	}
	err := w.Pool.QueryRow(ctx, `
		SELECT id, slug, name, branding->>'title', branding->>'logo_url', branding->>'primary_color'
		FROM tenants WHERE id = $1`, tenantID).
		Scan(&spec.ID, &spec.Slug, &spec.Name, &branding.Title, &branding.LogoURL, &branding.PrimaryColor)
	if err != nil {
		return err
	}
	deref := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	spec.BrandTitle, spec.LogoURL, spec.PrimaryColor = deref(branding.Title), deref(branding.LogoURL), deref(branding.PrimaryColor)
	spec.RedirectURIs = w.RedirectURIs
	info, err := w.Adapter.ProvisionTenant(ctx, spec)
	if err != nil {
		return err
	}
	_, err = w.Pool.Exec(ctx, `
		UPDATE tenants SET idp_status = 'ready', idp_issuer = $2, idp_client_id = $3, idp_error = NULL, idp_synced_at = now()
		WHERE id = $1`, tenantID, info.Issuer, info.ClientID)
	return err
}

func (w *Worker) syncUser(ctx context.Context, tenantID, userID uuid.UUID) error {
	var ready string
	if err := w.Pool.QueryRow(ctx, `SELECT idp_status FROM tenants WHERE id = $1`, tenantID).Scan(&ready); err != nil {
		return err
	}
	if ready != "ready" {
		return errRetryLater
	}
	var spec idp.UserSpec
	var status string
	err := db.WithTenantTx(db.WithTenant(ctx, tenantID), w.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			SELECT u.id, u.tenant_id, t.slug, u.email, u.display_name, u.status
			FROM users u JOIN tenants t ON t.id = u.tenant_id WHERE u.id = $1`, userID).
			Scan(&spec.ID, &spec.TenantID, &spec.TenantSlug, &spec.Email, &spec.DisplayName, &status); err != nil {
			return err
		}
		var err error
		spec.Claims, err = ComputeClaims(ctx, tx, userID)
		return err
	})
	if db.IsNoRows(err) {
		return nil // utilisateur supprimé entre-temps : rien à projeter
	}
	if err != nil {
		return err
	}
	spec.Active = status == "active"
	if !spec.Active {
		return w.Adapter.DisableUser(ctx, spec)
	}
	return w.Adapter.UpsertUser(ctx, spec)
}
