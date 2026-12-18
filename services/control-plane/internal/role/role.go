// Package role implémente le RBAC multi-entités : un rôle est toujours affecté
// sur une zone, et vaut pour ses descendants (sauf inherit=false). Chaque
// affectation porte une raison et peut avoir une date de fin (préparation de
// « l'accès suit la responsabilité », M5).
package role

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/andokevin/lockall/internal/db"
	"github.com/andokevin/lockall/internal/httpx"
	"github.com/andokevin/lockall/services/control-plane/internal/outbox"
)

// Role est un ensemble nommé de permissions.
type Role struct {
	ID          uuid.UUID `json:"id"`
	Key         string    `json:"key"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Permissions []string  `json:"permissions"`
	CreatedAt   time.Time `json:"created_at"`
}

// Assignment affecte un rôle à un utilisateur sur une zone.
type Assignment struct {
	ID          uuid.UUID  `json:"id"`
	UserID      uuid.UUID  `json:"user_id"`
	RoleID      uuid.UUID  `json:"role_id"`
	ZoneID      uuid.UUID  `json:"zone_id"`
	Inherit     bool       `json:"inherit"`
	Reason      string     `json:"reason"`
	OwnerUserID *uuid.UUID `json:"owner_user_id"`
	ValidFrom   time.Time  `json:"valid_from"`
	ValidTo     *time.Time `json:"valid_to"`
}

// EffectiveRole est un rôle effectif d'un utilisateur sur une zone donnée,
// avec l'affectation d'où il provient (pour expliquer « pourquoi »).
type EffectiveRole struct {
	Role         Role      `json:"role"`
	AssignmentID uuid.UUID `json:"assignment_id"`
	FromZoneID   uuid.UUID `json:"from_zone_id"`
	Inherited    bool      `json:"inherited"`
}

var (
	keyRe  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	permRe = regexp.MustCompile(`^[a-z][a-z0-9_]*(:[a-z][a-z0-9_]*)+$`)
)

// Store accède aux rôles et affectations.
type Store struct {
	Pool *pgxpool.Pool
}

const roleCols = "id, key, name, description, permissions, created_at"

func scanRole(row pgx.Row) (*Role, error) {
	var r Role
	return &r, row.Scan(&r.ID, &r.Key, &r.Name, &r.Description, &r.Permissions, &r.CreatedAt)
}

// CreateInput est le corps de POST /v1/roles.
type CreateInput struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Permissions []string `json:"permissions"`
}

// Create crée un rôle.
func (s *Store) Create(ctx context.Context, in CreateInput) (*Role, error) {
	errs := map[string]string{}
	if !keyRe.MatchString(in.Key) {
		errs["key"] = "must match ^[a-z][a-z0-9_]{0,39}$"
	}
	if n := len(strings.TrimSpace(in.Name)); n == 0 || n > 100 {
		errs["name"] = "must be between 1 and 100 characters"
	}
	if len(in.Description) > 500 {
		errs["description"] = "must be at most 500 characters"
	}
	if len(in.Permissions) > 100 {
		errs["permissions"] = "at most 100 permissions"
	}
	for _, p := range in.Permissions {
		if !permRe.MatchString(p) {
			errs["permissions"] = "each permission must look like resource:action (e.g. sales:read)"
			break
		}
	}
	if len(errs) > 0 {
		return nil, httpx.Validation(errs)
	}
	if in.Permissions == nil {
		in.Permissions = []string{}
	}
	tenantID, _ := db.TenantFrom(ctx)
	var out *Role
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var err error
		out, err = scanRole(tx.QueryRow(ctx,
			`INSERT INTO roles (tenant_id, key, name, description, permissions) VALUES ($1, $2, $3, $4, $5) RETURNING `+roleCols,
			tenantID, in.Key, strings.TrimSpace(in.Name), in.Description, in.Permissions))
		return err
	})
	if db.IsUniqueViolation(err) {
		return nil, httpx.Conflict("a role with this key already exists")
	}
	return out, err
}

// List renvoie les rôles du tenant.
func (s *Store) List(ctx context.Context) ([]Role, error) {
	out := []Role{}
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+roleCols+` FROM roles ORDER BY key`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanRole(rows)
			if err != nil {
				return err
			}
			out = append(out, *r)
		}
		return rows.Err()
	})
	return out, err
}

// AssignInput est le corps de POST /v1/role-assignments.
type AssignInput struct {
	UserID      uuid.UUID  `json:"user_id"`
	RoleID      uuid.UUID  `json:"role_id"`
	ZoneID      uuid.UUID  `json:"zone_id"`
	Inherit     *bool      `json:"inherit,omitempty"`
	Reason      string     `json:"reason"`
	OwnerUserID *uuid.UUID `json:"owner_user_id,omitempty"`
	ValidTo     *time.Time `json:"valid_to,omitempty"`
}

const assignCols = "id, user_id, role_id, zone_id, inherit, reason, owner_user_id, valid_from, valid_to"

func scanAssignment(row pgx.Row) (*Assignment, error) {
	var a Assignment
	return &a, row.Scan(&a.ID, &a.UserID, &a.RoleID, &a.ZoneID, &a.Inherit, &a.Reason, &a.OwnerUserID, &a.ValidFrom, &a.ValidTo)
}

// Assign affecte un rôle. Chaque droit a une raison ; le responsable (owner)
// ne peut pas être le bénéficiaire.
func (s *Store) Assign(ctx context.Context, in AssignInput) (*Assignment, error) {
	errs := map[string]string{}
	if n := len(strings.TrimSpace(in.Reason)); n < 3 || n > 500 {
		errs["reason"] = "must be between 3 and 500 characters"
	}
	if in.OwnerUserID != nil && *in.OwnerUserID == in.UserID {
		errs["owner_user_id"] = "the owner cannot be the holder of the right"
	}
	if in.ValidTo != nil && !in.ValidTo.After(time.Now()) {
		errs["valid_to"] = "must be in the future"
	}
	if len(errs) > 0 {
		return nil, httpx.Validation(errs)
	}
	inherit := true
	if in.Inherit != nil {
		inherit = *in.Inherit
	}
	tenantID, _ := db.TenantFrom(ctx)
	var out *Assignment
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `SELECT status FROM zones WHERE id = $1`, in.ZoneID).Scan(&status)
		if db.IsNoRows(err) {
			return httpx.NotFound("user, role or zone")
		}
		if err != nil {
			return err
		}
		if status != "active" {
			return httpx.Validation(map[string]string{"zone_id": "zone is archived"})
		}
		out, err = scanAssignment(tx.QueryRow(ctx, `
			INSERT INTO role_assignments (tenant_id, user_id, role_id, zone_id, inherit, reason, owner_user_id, valid_to)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING `+assignCols,
			tenantID, in.UserID, in.RoleID, in.ZoneID, inherit, strings.TrimSpace(in.Reason), in.OwnerUserID, in.ValidTo))
		if err != nil {
			return err
		}
		if err := outbox.BumpRights(ctx, tx, tenantID, []uuid.UUID{in.UserID}, nil); err != nil {
			return err
		}
		if in.ValidTo != nil {
			// À l'échéance, les claims doivent être recalculés sans attendre un autre changement.
			at := in.ValidTo.Add(time.Second)
			return outbox.Enqueue(ctx, tx, tenantID, outbox.KindUserExpire, in.UserID, &at)
		}
		return nil
	})
	if db.IsForeignKeyViolation(err) {
		return nil, httpx.NotFound("user, role or zone")
	}
	return out, err
}

// End met fin à une affectation immédiatement (sans la supprimer : historique).
func (s *Store) End(ctx context.Context, id uuid.UUID) (*Assignment, error) {
	var out *Assignment
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var err error
		out, err = scanAssignment(tx.QueryRow(ctx, `
			UPDATE role_assignments SET valid_to = now()
			WHERE id = $1 AND (valid_to IS NULL OR valid_to > now())
			RETURNING `+assignCols, id))
		if err != nil {
			return err
		}
		tenantID, _ := db.TenantFrom(ctx)
		return outbox.BumpRights(ctx, tx, tenantID, []uuid.UUID{out.UserID}, nil)
	})
	if db.IsNoRows(err) {
		return nil, httpx.NotFound("active role assignment")
	}
	return out, err
}

// ListForUser renvoie les affectations actives d'un utilisateur.
func (s *Store) ListForUser(ctx context.Context, userID uuid.UUID) ([]Assignment, error) {
	out := []Assignment{}
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT `+assignCols+` FROM role_assignments
			WHERE user_id = $1 AND valid_from <= now() AND (valid_to IS NULL OR valid_to > now())
			ORDER BY valid_from`, userID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			a, err := scanAssignment(rows)
			if err != nil {
				return err
			}
			out = append(out, *a)
		}
		return rows.Err()
	})
	return out, err
}

// EffectiveRoles calcule les rôles effectifs d'un utilisateur sur une zone :
// affectations actives sur la zone elle-même, ou sur un ancêtre si l'affectation
// est héritable. Un utilisateur non actif n'a aucun rôle effectif.
func (s *Store) EffectiveRoles(ctx context.Context, userID, zoneID uuid.UUID) ([]EffectiveRole, error) {
	out := []EffectiveRole{}
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM zones WHERE id = $1)`, zoneID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return httpx.NotFound("zone")
		}
		rows, err := tx.Query(ctx, `
			SELECT r.id, r.key, r.name, r.description, r.permissions, r.created_at,
			       a.id, az.id, az.id <> tz.id
			FROM role_assignments a
			JOIN users u  ON u.id  = a.user_id AND u.status = 'active'
			JOIN roles r  ON r.id  = a.role_id
			JOIN zones az ON az.id = a.zone_id
			JOIN zones tz ON tz.id = $2
			WHERE a.user_id = $1
			  AND a.valid_from <= now() AND (a.valid_to IS NULL OR a.valid_to > now())
			  AND (tz.id = az.id OR (a.inherit AND tz.path <@ az.path))
			ORDER BY r.key, nlevel(az.path) DESC`, userID, zoneID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e EffectiveRole
			r := &e.Role
			if err := rows.Scan(&r.ID, &r.Key, &r.Name, &r.Description, &r.Permissions, &r.CreatedAt,
				&e.AssignmentID, &e.FromZoneID, &e.Inherited); err != nil {
				return err
			}
			out = append(out, e)
		}
		return rows.Err()
	})
	return out, err
}
