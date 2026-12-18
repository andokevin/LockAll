// Package tenant gère le registre des organisations clientes (tenants) :
// identité, configuration de sécurité et branding.
package tenant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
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

// Statuts possibles d'un tenant.
const (
	StatusActive    = "active"
	StatusSuspended = "suspended"
)

// Settings est la configuration de sécurité d'un tenant.
type Settings struct {
	MaxZoneDepth      int  `json:"max_zone_depth"`
	PasswordMinLength int  `json:"password_min_length"`
	MFARequired       bool `json:"mfa_required"`
}

// DefaultSettings renvoie une configuration sûre par défaut.
func DefaultSettings() Settings {
	return Settings{MaxZoneDepth: 6, PasswordMinLength: 12, MFARequired: true}
}

// Branding est l'identité visuelle d'un tenant (répercutée sur Authentik en M2).
type Branding struct {
	Title          string `json:"title,omitempty"`
	LogoURL        string `json:"logo_url,omitempty"`
	PrimaryColor   string `json:"primary_color,omitempty"`
	SecondaryColor string `json:"secondary_color,omitempty"`
}

// Tenant est une organisation cliente.
type Tenant struct {
	ID        uuid.UUID `json:"id"`
	Slug      string    `json:"slug"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	Settings  Settings  `json:"settings"`
	Branding  Branding  `json:"branding"`
	IDP       IDPState  `json:"idp"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// IDPState est l'état du provisionnement du tenant dans l'IdP.
type IDPState struct {
	Status   string     `json:"status"` // pending | ready | failed
	Issuer   *string    `json:"issuer"`
	ClientID *string    `json:"client_id"`
	Error    *string    `json:"error,omitempty"`
	SyncedAt *time.Time `json:"synced_at"`
}

var (
	slugRe  = regexp.MustCompile(`^[a-z][a-z0-9-]{1,38}[a-z0-9]$`)
	colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

// ValidSlug indique si s est un slug de tenant valide.
func ValidSlug(s string) bool { return slugRe.MatchString(s) }

func (s Settings) validate(errs map[string]string) {
	if s.MaxZoneDepth < 1 || s.MaxZoneDepth > 10 {
		errs["settings.max_zone_depth"] = "must be between 1 and 10"
	}
	if s.PasswordMinLength < 12 || s.PasswordMinLength > 128 {
		errs["settings.password_min_length"] = "must be between 12 and 128"
	}
}

func (b Branding) validate(errs map[string]string) {
	if len(b.Title) > 100 {
		errs["branding.title"] = "must be at most 100 characters"
	}
	if b.LogoURL != "" {
		u, err := url.Parse(b.LogoURL)
		if err != nil || u.Scheme != "https" || u.Host == "" || len(b.LogoURL) > 500 {
			errs["branding.logo_url"] = "must be an absolute https URL"
		}
	}
	for field, c := range map[string]string{"branding.primary_color": b.PrimaryColor, "branding.secondary_color": b.SecondaryColor} {
		if c != "" && !colorRe.MatchString(c) {
			errs[field] = "must be a hex color like #1a2b3c"
		}
	}
}

func validateName(name string, errs map[string]string) {
	if n := len(strings.TrimSpace(name)); n == 0 || n > 200 {
		errs["name"] = "must be between 1 and 200 characters"
	}
}

// CreateInput est le corps de POST /admin/tenants.
type CreateInput struct {
	Slug     string    `json:"slug"`
	Name     string    `json:"name"`
	Template string    `json:"template,omitempty"`
	Settings *Settings `json:"settings,omitempty"`
	Branding *Branding `json:"branding,omitempty"`
}

// Validate vérifie l'entrée et complète les valeurs par défaut.
func (in *CreateInput) Validate() error {
	errs := map[string]string{}
	if !ValidSlug(in.Slug) {
		errs["slug"] = "must be 3-40 chars: lowercase letters, digits and hyphens, starting with a letter"
	}
	validateName(in.Name, errs)
	if in.Settings == nil {
		s := DefaultSettings()
		in.Settings = &s
	}
	in.Settings.validate(errs)
	if in.Branding == nil {
		in.Branding = &Branding{}
	}
	in.Branding.validate(errs)
	if in.Template != "" {
		if _, ok := Templates[in.Template]; !ok {
			errs["template"] = "unknown template"
		}
	}
	if len(errs) > 0 {
		return httpx.Validation(errs)
	}
	return nil
}

// UpdateInput est le corps de PATCH /admin/tenants/{slug} (champs optionnels).
type UpdateInput struct {
	Name     *string   `json:"name,omitempty"`
	Status   *string   `json:"status,omitempty"`
	Settings *Settings `json:"settings,omitempty"`
	Branding *Branding `json:"branding,omitempty"`
}

// Validate vérifie les champs présents.
func (in *UpdateInput) Validate() error {
	errs := map[string]string{}
	if in.Name != nil {
		validateName(*in.Name, errs)
	}
	if in.Status != nil && *in.Status != StatusActive && *in.Status != StatusSuspended {
		errs["status"] = "must be active or suspended"
	}
	if in.Settings != nil {
		in.Settings.validate(errs)
	}
	if in.Branding != nil {
		in.Branding.validate(errs)
	}
	if len(errs) > 0 {
		return httpx.Validation(errs)
	}
	return nil
}

// ZoneTypeSpec décrit un type de zone d'un gabarit.
type ZoneTypeSpec struct {
	Key, Label, Parent string
}

// Templates sont des hiérarchies de zones prêtes à l'emploi, appliquées à la
// création d'un tenant. L'ordre compte : un parent précède ses enfants.
var Templates = map[string][]ZoneTypeSpec{
	"banque": {
		{Key: "pays", Label: "Pays"},
		{Key: "region", Label: "Région", Parent: "pays"},
		{Key: "agence", Label: "Agence", Parent: "region"},
	},
	"retail": {
		{Key: "pays", Label: "Pays"},
		{Key: "region", Label: "Région", Parent: "pays"},
		{Key: "magasin", Label: "Magasin", Parent: "region"},
	},
}

// Store accède au registre des tenants.
type Store struct {
	Pool *pgxpool.Pool
}

const cols = "id, slug, name, status, settings, branding, idp_status, idp_issuer, idp_client_id, idp_error, idp_synced_at, created_at, updated_at"

func scan(row pgx.Row) (*Tenant, error) {
	var t Tenant
	var settings, branding []byte
	if err := row.Scan(&t.ID, &t.Slug, &t.Name, &t.Status, &settings, &branding,
		&t.IDP.Status, &t.IDP.Issuer, &t.IDP.ClientID, &t.IDP.Error, &t.IDP.SyncedAt, &t.CreatedAt, &t.UpdatedAt); err != nil {
		return nil, err
	}
	t.Settings = DefaultSettings()
	if err := json.Unmarshal(settings, &t.Settings); err != nil {
		return nil, fmt.Errorf("decode settings: %w", err)
	}
	if err := json.Unmarshal(branding, &t.Branding); err != nil {
		return nil, fmt.Errorf("decode branding: %w", err)
	}
	return &t, nil
}

// Create crée un tenant et, si demandé, applique un gabarit de types de zones,
// le tout dans une seule transaction.
func (s *Store) Create(ctx context.Context, in CreateInput) (*Tenant, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	settings, _ := json.Marshal(in.Settings)
	branding, _ := json.Marshal(in.Branding)
	var t *Tenant
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var err error
		t, err = scan(tx.QueryRow(ctx,
			`INSERT INTO tenants (slug, name, settings, branding) VALUES ($1, $2, $3, $4) RETURNING `+cols,
			in.Slug, strings.TrimSpace(in.Name), settings, branding))
		if err != nil {
			return err
		}
		if err := outbox.Enqueue(ctx, tx, t.ID, outbox.KindTenantProvision, t.ID, nil); err != nil {
			return err
		}
		if in.Template == "" {
			return nil
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", t.ID.String()); err != nil {
			return err
		}
		ids := map[string]uuid.UUID{}
		levels := map[string]int{}
		for _, zt := range Templates[in.Template] {
			var parent *uuid.UUID
			level := 1
			if zt.Parent != "" {
				p := ids[zt.Parent]
				parent = &p
				level = levels[zt.Parent] + 1
			}
			var id uuid.UUID
			if err := tx.QueryRow(ctx,
				`INSERT INTO zone_types (tenant_id, key, label, parent_type_id, level) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
				t.ID, zt.Key, zt.Label, parent, level).Scan(&id); err != nil {
				return fmt.Errorf("apply template: %w", err)
			}
			ids[zt.Key], levels[zt.Key] = id, level
		}
		return nil
	})
	if db.IsUniqueViolation(err) {
		return nil, httpx.Conflict("a tenant with this slug already exists")
	}
	return t, err
}

// GetBySlug renvoie un tenant par son slug.
func (s *Store) GetBySlug(ctx context.Context, slug string) (*Tenant, error) {
	t, err := scan(s.Pool.QueryRow(ctx, `SELECT `+cols+` FROM tenants WHERE slug = $1`, slug))
	if db.IsNoRows(err) {
		return nil, httpx.NotFound("tenant")
	}
	return t, err
}

// List renvoie une page de tenants, triée par id (pagination par curseur).
func (s *Store) List(ctx context.Context, after uuid.UUID, limit int) ([]Tenant, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+cols+` FROM tenants WHERE id > $1 ORDER BY id LIMIT $2`, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Tenant{}
	for rows.Next() {
		t, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// Update applique une modification partielle.
func (s *Store) Update(ctx context.Context, slug string, in UpdateInput) (*Tenant, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	var settings, branding []byte
	if in.Settings != nil {
		settings, _ = json.Marshal(in.Settings)
	}
	if in.Branding != nil {
		branding, _ = json.Marshal(in.Branding)
	}
	var t *Tenant
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var err error
		t, err = scan(tx.QueryRow(ctx, `
			UPDATE tenants SET
				name       = COALESCE($2, name),
				status     = COALESCE($3, status),
				settings   = COALESCE($4::jsonb, settings),
				branding   = COALESCE($5::jsonb, branding),
				updated_at = now()
			WHERE slug = $1
			RETURNING `+cols, slug, in.Name, in.Status, settings, branding))
		if err != nil {
			return err
		}
		// Nom ou branding modifiés : l'IdP doit refléter le changement.
		return outbox.Enqueue(ctx, tx, t.ID, outbox.KindTenantProvision, t.ID, nil)
	})
	if db.IsNoRows(err) {
		return nil, httpx.NotFound("tenant")
	}
	return t, err
}

// ErrSuspended signale un tenant suspendu.
var ErrSuspended = errors.New("tenant suspended")
