// Package user gère les identités d'un tenant et leurs rattachements aux zones.
// Le control plane est la source de vérité ; l'IdP (Authentik, M2) n'en est
// qu'une projection.
package user

import (
	"context"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/andokevin/lockall/internal/db"
	"github.com/andokevin/lockall/internal/httpx"
	"github.com/andokevin/lockall/services/control-plane/internal/outbox"
)

// Statuts d'un utilisateur.
const (
	StatusActive    = "active"
	StatusSuspended = "suspended"
	StatusFrozen    = "frozen"
	StatusLeft      = "left"
)

var validStatus = map[string]bool{StatusActive: true, StatusSuspended: true, StatusFrozen: true, StatusLeft: true}

// User est une identité humaine d'un tenant.
type User struct {
	ID          uuid.UUID `json:"id"`
	ExternalID  *string   `json:"external_id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	Status      string    `json:"status"`
	// RightsVersion augmente à chaque changement des Zone Claims (claim zv du jeton).
	RightsVersion int64     `json:"rights_version"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// Membership rattache un utilisateur à une zone pour une période.
type Membership struct {
	ID        uuid.UUID  `json:"id"`
	UserID    uuid.UUID  `json:"user_id"`
	ZoneID    uuid.UUID  `json:"zone_id"`
	Kind      string     `json:"kind"`
	ValidFrom time.Time  `json:"valid_from"`
	ValidTo   *time.Time `json:"valid_to"`
}

// Store accède aux utilisateurs.
type Store struct {
	Pool *pgxpool.Pool
}

const cols = "id, external_id, email, display_name, status, rights_version, created_at, updated_at"

func scan(row pgx.Row) (*User, error) {
	var u User
	return &u, row.Scan(&u.ID, &u.ExternalID, &u.Email, &u.DisplayName, &u.Status, &u.RightsVersion, &u.CreatedAt, &u.UpdatedAt)
}

// CreateInput est le corps de POST /v1/users.
type CreateInput struct {
	Email       string  `json:"email"`
	DisplayName string  `json:"display_name"`
	ExternalID  *string `json:"external_id,omitempty"`
}

func normalizeEmail(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || len(s) > 254 || !strings.Contains(s[strings.LastIndex(s, "@"):], ".") {
		return "", false
	}
	return s, true
}

func validDisplayName(s string) bool {
	n := len(strings.TrimSpace(s))
	return n > 0 && n <= 200
}

// Create crée un utilisateur dans le tenant courant.
func (s *Store) Create(ctx context.Context, in CreateInput) (*User, error) {
	errs := map[string]string{}
	email, ok := normalizeEmail(in.Email)
	if !ok {
		errs["email"] = "must be a valid email address"
	}
	if !validDisplayName(in.DisplayName) {
		errs["display_name"] = "must be between 1 and 200 characters"
	}
	if in.ExternalID != nil && len(*in.ExternalID) > 200 {
		errs["external_id"] = "must be at most 200 characters"
	}
	if len(errs) > 0 {
		return nil, httpx.Validation(errs)
	}
	tenantID, _ := db.TenantFrom(ctx)
	var out *User
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var err error
		out, err = scan(tx.QueryRow(ctx,
			`INSERT INTO users (tenant_id, email, display_name, external_id) VALUES ($1, $2, $3, $4) RETURNING `+cols,
			tenantID, email, strings.TrimSpace(in.DisplayName), in.ExternalID))
		if err != nil {
			return err
		}
		return outbox.Enqueue(ctx, tx, tenantID, outbox.KindUserSync, out.ID, nil)
	})
	if db.IsUniqueViolation(err) {
		return nil, httpx.Conflict("a user with this email already exists in this tenant")
	}
	return out, err
}

// Get renvoie un utilisateur du tenant courant.
func (s *Store) Get(ctx context.Context, id uuid.UUID) (*User, error) {
	var out *User
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var err error
		out, err = scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM users WHERE id = $1`, id))
		return err
	})
	if db.IsNoRows(err) {
		return nil, httpx.NotFound("user")
	}
	return out, err
}

// List renvoie une page d'utilisateurs.
func (s *Store) List(ctx context.Context, after uuid.UUID, limit int) ([]User, error) {
	out := []User{}
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+cols+` FROM users WHERE id > $1 ORDER BY id LIMIT $2`, after, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			u, err := scan(rows)
			if err != nil {
				return err
			}
			out = append(out, *u)
		}
		return rows.Err()
	})
	return out, err
}

// UpdateInput est le corps de PATCH /v1/users/{id}. Seuls ces champs sont
// modifiables : les rôles ne se changent jamais par ce biais (mass assignment).
type UpdateInput struct {
	DisplayName *string `json:"display_name,omitempty"`
	Status      *string `json:"status,omitempty"`
}

// Update modifie un utilisateur.
func (s *Store) Update(ctx context.Context, id uuid.UUID, in UpdateInput) (*User, error) {
	errs := map[string]string{}
	if in.DisplayName != nil && !validDisplayName(*in.DisplayName) {
		errs["display_name"] = "must be between 1 and 200 characters"
	}
	if in.Status != nil && !validStatus[*in.Status] {
		errs["status"] = "must be one of active, suspended, frozen, left"
	}
	if len(errs) > 0 {
		return nil, httpx.Validation(errs)
	}
	var out *User
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var err error
		out, err = scan(tx.QueryRow(ctx, `
			UPDATE users SET
				display_name = COALESCE($2, display_name),
				status       = COALESCE($3, status),
				updated_at   = now()
			WHERE id = $1 RETURNING `+cols, id, in.DisplayName, in.Status))
		if err != nil {
			return err
		}
		tenantID, _ := db.TenantFrom(ctx)
		return outbox.Enqueue(ctx, tx, tenantID, outbox.KindUserSync, out.ID, nil)
	})
	if db.IsNoRows(err) {
		return nil, httpx.NotFound("user")
	}
	return out, err
}

// MembershipInput est le corps de POST /v1/users/{id}/zones.
type MembershipInput struct {
	ZoneID  uuid.UUID  `json:"zone_id"`
	Kind    string     `json:"kind"`
	ValidTo *time.Time `json:"valid_to,omitempty"`
}

// AddMembership rattache un utilisateur à une zone.
func (s *Store) AddMembership(ctx context.Context, userID uuid.UUID, in MembershipInput) (*Membership, error) {
	if in.Kind == "" {
		in.Kind = "primary"
	}
	errs := map[string]string{}
	if in.Kind != "primary" && in.Kind != "secondary" && in.Kind != "temporary" {
		errs["kind"] = "must be primary, secondary or temporary"
	}
	if in.ValidTo != nil && !in.ValidTo.After(time.Now()) {
		errs["valid_to"] = "must be in the future"
	}
	if in.Kind == "temporary" && in.ValidTo == nil {
		errs["valid_to"] = "is required for a temporary membership"
	}
	if len(errs) > 0 {
		return nil, httpx.Validation(errs)
	}
	tenantID, _ := db.TenantFrom(ctx)
	var m Membership
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO user_zone_memberships (tenant_id, user_id, zone_id, kind, valid_to)
			VALUES ($1, $2, $3, $4, $5)
			RETURNING id, user_id, zone_id, kind, valid_from, valid_to`,
			tenantID, userID, in.ZoneID, in.Kind, in.ValidTo).
			Scan(&m.ID, &m.UserID, &m.ZoneID, &m.Kind, &m.ValidFrom, &m.ValidTo)
	})
	if db.IsForeignKeyViolation(err) {
		// Utilisateur ou zone inconnus — ou appartenant à un autre tenant :
		// la réponse est la même, sans rien révéler.
		return nil, httpx.NotFound("user or zone")
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// ActiveMemberships renvoie les rattachements en cours d'un utilisateur.
func (s *Store) ActiveMemberships(ctx context.Context, userID uuid.UUID) ([]Membership, error) {
	if _, err := s.Get(ctx, userID); err != nil {
		return nil, err
	}
	out := []Membership{}
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, user_id, zone_id, kind, valid_from, valid_to FROM user_zone_memberships
			WHERE user_id = $1 AND valid_from <= now() AND (valid_to IS NULL OR valid_to > now())
			ORDER BY valid_from`, userID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var m Membership
			if err := rows.Scan(&m.ID, &m.UserID, &m.ZoneID, &m.Kind, &m.ValidFrom, &m.ValidTo); err != nil {
				return err
			}
			out = append(out, m)
		}
		return rows.Err()
	})
	return out, err
}
