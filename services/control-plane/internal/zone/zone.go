// Package zone gère la hiérarchie configurable de chaque tenant : les types de
// zones (ex. Pays > Région > Agence) et les zones elles-mêmes, stockées sous
// forme d'arbre PostgreSQL ltree. Toutes les opérations passent par
// db.WithTenantTx : la RLS isole les tenants.
package zone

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

// Type est un niveau de la hiérarchie d'un tenant.
type Type struct {
	ID           uuid.UUID  `json:"id"`
	Key          string     `json:"key"`
	Label        string     `json:"label"`
	ParentTypeID *uuid.UUID `json:"parent_type_id"`
	Level        int        `json:"level"`
	CreatedAt    time.Time  `json:"created_at"`
}

// Zone est un nœud de l'arbre (une agence, une région…).
type Zone struct {
	ID        uuid.UUID  `json:"id"`
	TypeID    uuid.UUID  `json:"type_id"`
	ParentID  *uuid.UUID `json:"parent_id"`
	Path      string     `json:"path"`
	Name      string     `json:"name"`
	Status    string     `json:"status"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

var keyRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// Label ltree dérivé d'un identifiant stable (jamais du nom, qui peut changer).
func label(id uuid.UUID) string { return "z" + strings.ReplaceAll(id.String(), "-", "") }

// Store accède aux types de zones et aux zones.
type Store struct {
	Pool *pgxpool.Pool
}

// ---------- Types de zones ----------

// CreateTypeInput est le corps de POST /v1/zone-types.
type CreateTypeInput struct {
	Key          string     `json:"key"`
	Label        string     `json:"label"`
	ParentTypeID *uuid.UUID `json:"parent_type_id"`
}

const typeCols = "id, key, label, parent_type_id, level, created_at"

func scanType(row pgx.Row) (*Type, error) {
	var t Type
	return &t, row.Scan(&t.ID, &t.Key, &t.Label, &t.ParentTypeID, &t.Level, &t.CreatedAt)
}

// maxDepth lit la profondeur maximale configurée pour le tenant courant.
func maxDepth(ctx context.Context, tx pgx.Tx) (int, error) {
	var d int
	err := tx.QueryRow(ctx,
		`SELECT COALESCE((settings->>'max_zone_depth')::int, 6) FROM tenants WHERE id = app_current_tenant()`).Scan(&d)
	return d, err
}

// CreateType crée un type de zone. Le parent est immuable ensuite : aucun
// cycle n'est donc possible.
func (s *Store) CreateType(ctx context.Context, in CreateTypeInput) (*Type, error) {
	errs := map[string]string{}
	if !keyRe.MatchString(in.Key) {
		errs["key"] = "must match ^[a-z][a-z0-9_]{0,39}$"
	}
	if n := len(strings.TrimSpace(in.Label)); n == 0 || n > 100 {
		errs["label"] = "must be between 1 and 100 characters"
	}
	if len(errs) > 0 {
		return nil, httpx.Validation(errs)
	}
	tenantID, _ := db.TenantFrom(ctx)
	var out *Type
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		level := 1
		if in.ParentTypeID != nil {
			parent, err := scanType(tx.QueryRow(ctx, `SELECT `+typeCols+` FROM zone_types WHERE id = $1`, *in.ParentTypeID))
			if db.IsNoRows(err) {
				return httpx.Validation(map[string]string{"parent_type_id": "unknown zone type"})
			}
			if err != nil {
				return err
			}
			level = parent.Level + 1
		}
		depth, err := maxDepth(ctx, tx)
		if err != nil {
			return err
		}
		if level > depth {
			return httpx.Validation(map[string]string{"parent_type_id": "maximum hierarchy depth reached"})
		}
		out, err = scanType(tx.QueryRow(ctx,
			`INSERT INTO zone_types (tenant_id, key, label, parent_type_id, level) VALUES ($1, $2, $3, $4, $5) RETURNING `+typeCols,
			tenantID, in.Key, strings.TrimSpace(in.Label), in.ParentTypeID, level))
		return err
	})
	if db.IsUniqueViolation(err) {
		return nil, httpx.Conflict("a zone type with this key already exists")
	}
	if db.IsForeignKeyViolation(err) {
		return nil, httpx.Validation(map[string]string{"parent_type_id": "unknown zone type"})
	}
	return out, err
}

// ListTypes renvoie tous les types du tenant, du plus haut au plus bas niveau.
func (s *Store) ListTypes(ctx context.Context) ([]Type, error) {
	out := []Type{}
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+typeCols+` FROM zone_types ORDER BY level, key`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			t, err := scanType(rows)
			if err != nil {
				return err
			}
			out = append(out, *t)
		}
		return rows.Err()
	})
	return out, err
}

// UpdateTypeLabel renomme un type (seul le libellé est modifiable).
func (s *Store) UpdateTypeLabel(ctx context.Context, id uuid.UUID, lbl string) (*Type, error) {
	if n := len(strings.TrimSpace(lbl)); n == 0 || n > 100 {
		return nil, httpx.Validation(map[string]string{"label": "must be between 1 and 100 characters"})
	}
	var out *Type
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var err error
		out, err = scanType(tx.QueryRow(ctx,
			`UPDATE zone_types SET label = $2 WHERE id = $1 RETURNING `+typeCols, id, strings.TrimSpace(lbl)))
		return err
	})
	if db.IsNoRows(err) {
		return nil, httpx.NotFound("zone type")
	}
	return out, err
}

// DeleteType supprime un type inutilisé.
func (s *Store) DeleteType(ctx context.Context, id uuid.UUID) error {
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM zone_types WHERE id = $1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("zone type")
		}
		return nil
	})
	if db.IsForeignKeyViolation(err) {
		return httpx.Conflict("zone type is used by zones or child types")
	}
	return err
}

// ---------- Zones ----------

const zoneCols = "id, type_id, parent_id, path::text, name, status, created_at, updated_at"

func scanZone(row pgx.Row) (*Zone, error) {
	var z Zone
	return &z, row.Scan(&z.ID, &z.TypeID, &z.ParentID, &z.Path, &z.Name, &z.Status, &z.CreatedAt, &z.UpdatedAt)
}

// CreateInput est le corps de POST /v1/zones.
type CreateInput struct {
	TypeID   uuid.UUID  `json:"type_id"`
	ParentID *uuid.UUID `json:"parent_id"`
	Name     string     `json:"name"`
}

func validName(name string) bool {
	n := len(strings.TrimSpace(name))
	return n > 0 && n <= 200
}

// checkParentType vérifie que typeID est bien un enfant direct du type du parent
// (ou un type racine si parent est nil).
func checkParentType(ctx context.Context, tx pgx.Tx, typeID uuid.UUID, parentTypeID *uuid.UUID) error {
	t, err := scanType(tx.QueryRow(ctx, `SELECT `+typeCols+` FROM zone_types WHERE id = $1`, typeID))
	if db.IsNoRows(err) {
		return httpx.Validation(map[string]string{"type_id": "unknown zone type"})
	}
	if err != nil {
		return err
	}
	switch {
	case parentTypeID == nil && t.ParentTypeID != nil:
		return httpx.Validation(map[string]string{"parent_id": "a zone of this type must have a parent"})
	case parentTypeID != nil && (t.ParentTypeID == nil || *t.ParentTypeID != *parentTypeID):
		return httpx.Validation(map[string]string{"type_id": "this zone type cannot be placed under the parent's type"})
	}
	return nil
}

// Create crée une zone. Le chemin ltree est calculé côté serveur.
func (s *Store) Create(ctx context.Context, in CreateInput) (*Zone, error) {
	if !validName(in.Name) {
		return nil, httpx.Validation(map[string]string{"name": "must be between 1 and 200 characters"})
	}
	tenantID, _ := db.TenantFrom(ctx)
	id := uuid.New()
	var out *Zone
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		path := label(id)
		var parentTypeID *uuid.UUID
		if in.ParentID != nil {
			parent, err := scanZone(tx.QueryRow(ctx, `SELECT `+zoneCols+` FROM zones WHERE id = $1`, *in.ParentID))
			if db.IsNoRows(err) {
				return httpx.Validation(map[string]string{"parent_id": "unknown zone"})
			}
			if err != nil {
				return err
			}
			if parent.Status != "active" {
				return httpx.Validation(map[string]string{"parent_id": "parent zone is archived"})
			}
			parentTypeID = &parent.TypeID
			path = parent.Path + "." + path
		}
		if err := checkParentType(ctx, tx, in.TypeID, parentTypeID); err != nil {
			return err
		}
		var err error
		out, err = scanZone(tx.QueryRow(ctx,
			`INSERT INTO zones (id, tenant_id, type_id, parent_id, path, name) VALUES ($1, $2, $3, $4, $5::ltree, $6) RETURNING `+zoneCols,
			id, tenantID, in.TypeID, in.ParentID, path, strings.TrimSpace(in.Name)))
		return err
	})
	return out, err
}

// Get renvoie une zone du tenant courant.
func (s *Store) Get(ctx context.Context, id uuid.UUID) (*Zone, error) {
	var out *Zone
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var err error
		out, err = scanZone(tx.QueryRow(ctx, `SELECT `+zoneCols+` FROM zones WHERE id = $1`, id))
		return err
	})
	if db.IsNoRows(err) {
		return nil, httpx.NotFound("zone")
	}
	return out, err
}

func (s *Store) list(ctx context.Context, query string, args ...any) ([]Zone, error) {
	out := []Zone{}
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			z, err := scanZone(rows)
			if err != nil {
				return err
			}
			out = append(out, *z)
		}
		return rows.Err()
	})
	return out, err
}

// List renvoie les zones racines (parent nil) ou les enfants directs d'une zone.
func (s *Store) List(ctx context.Context, parentID *uuid.UUID, after uuid.UUID, limit int) ([]Zone, error) {
	if parentID == nil {
		return s.list(ctx, `SELECT `+zoneCols+` FROM zones WHERE parent_id IS NULL AND id > $1 ORDER BY id LIMIT $2`, after, limit)
	}
	return s.list(ctx, `SELECT `+zoneCols+` FROM zones WHERE parent_id = $1 AND id > $2 ORDER BY id LIMIT $3`, *parentID, after, limit)
}

// Descendants renvoie tous les descendants d'une zone (sans la zone elle-même).
func (s *Store) Descendants(ctx context.Context, id uuid.UUID) ([]Zone, error) {
	if _, err := s.Get(ctx, id); err != nil {
		return nil, err
	}
	return s.list(ctx, `
		SELECT `+zoneCols+` FROM zones
		WHERE path <@ (SELECT path FROM zones WHERE id = $1) AND id <> $1
		ORDER BY nlevel(path), name`, id)
}

// Ancestors renvoie les ancêtres d'une zone, de la racine au parent direct.
func (s *Store) Ancestors(ctx context.Context, id uuid.UUID) ([]Zone, error) {
	if _, err := s.Get(ctx, id); err != nil {
		return nil, err
	}
	return s.list(ctx, `
		SELECT `+zoneCols+` FROM zones
		WHERE path @> (SELECT path FROM zones WHERE id = $1) AND id <> $1
		ORDER BY nlevel(path)`, id)
}

// Rename change le nom d'une zone (le chemin ne dépend pas du nom).
func (s *Store) Rename(ctx context.Context, id uuid.UUID, name string) (*Zone, error) {
	if !validName(name) {
		return nil, httpx.Validation(map[string]string{"name": "must be between 1 and 200 characters"})
	}
	var out *Zone
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var err error
		out, err = scanZone(tx.QueryRow(ctx,
			`UPDATE zones SET name = $2, updated_at = now() WHERE id = $1 RETURNING `+zoneCols, id, strings.TrimSpace(name)))
		return err
	})
	if db.IsNoRows(err) {
		return nil, httpx.NotFound("zone")
	}
	return out, err
}

// Move déplace une zone et tout son sous-arbre sous un nouveau parent, en une
// seule transaction. Interdit : se placer sous soi-même ou un descendant,
// violer la hiérarchie des types.
func (s *Store) Move(ctx context.Context, id, newParentID uuid.UUID) (*Zone, error) {
	var out *Zone
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		// Verrou sur les deux zones, dans un ordre stable pour éviter les interblocages.
		if _, err := tx.Exec(ctx, `SELECT id FROM zones WHERE id IN ($1, $2) ORDER BY id FOR UPDATE`, id, newParentID); err != nil {
			return err
		}
		z, err := scanZone(tx.QueryRow(ctx, `SELECT `+zoneCols+` FROM zones WHERE id = $1`, id))
		if db.IsNoRows(err) {
			return httpx.NotFound("zone")
		}
		if err != nil {
			return err
		}
		p, err := scanZone(tx.QueryRow(ctx, `SELECT `+zoneCols+` FROM zones WHERE id = $1`, newParentID))
		if db.IsNoRows(err) {
			return httpx.Validation(map[string]string{"parent_id": "unknown zone"})
		}
		if err != nil {
			return err
		}
		if p.Path == z.Path || strings.HasPrefix(p.Path, z.Path+".") {
			return httpx.Validation(map[string]string{"parent_id": "a zone cannot be moved under itself or one of its descendants"})
		}
		if p.Status != "active" {
			return httpx.Validation(map[string]string{"parent_id": "parent zone is archived"})
		}
		if err := checkParentType(ctx, tx, z.TypeID, &p.TypeID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE zones SET
				path = $2::ltree || subpath(path, nlevel($1::ltree) - 1),
				updated_at = now()
			WHERE path <@ $1::ltree`, z.Path, p.Path); err != nil {
			return err
		}
		out, err = scanZone(tx.QueryRow(ctx,
			`UPDATE zones SET parent_id = $2 WHERE id = $1 RETURNING `+zoneCols, id, newParentID))
		if err != nil {
			return err
		}
		// Les chemins ont changé : les Zone Claims des utilisateurs ayant un rôle
		// dans le sous-arbre déplacé doivent être recalculés.
		rows, err := tx.Query(ctx, `
			SELECT DISTINCT a.user_id FROM role_assignments a
			JOIN zones z ON z.id = a.zone_id
			WHERE z.path <@ $1::ltree AND (a.valid_to IS NULL OR a.valid_to > now())`, out.Path)
		if err != nil {
			return err
		}
		users, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		tenantID, _ := db.TenantFrom(ctx)
		return outbox.BumpRights(ctx, tx, tenantID, users, nil)
	})
	return out, err
}

// Archive archive une zone sans descendant actif. On n'efface pas une zone :
// des droits passés y font référence (audit).
func (s *Store) Archive(ctx context.Context, id uuid.UUID) (*Zone, error) {
	var out *Zone
	err := db.WithTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var active int
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM zones
			WHERE path <@ (SELECT path FROM zones WHERE id = $1) AND id <> $1 AND status = 'active'`, id).Scan(&active); err != nil {
			return err
		}
		if active > 0 {
			return httpx.Conflict("archive the child zones first")
		}
		var err error
		out, err = scanZone(tx.QueryRow(ctx,
			`UPDATE zones SET status = 'archived', updated_at = now() WHERE id = $1 RETURNING `+zoneCols, id))
		return err
	})
	if db.IsNoRows(err) {
		return nil, httpx.NotFound("zone")
	}
	return out, err
}
