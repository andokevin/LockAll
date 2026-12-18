package api_test

// Tests d'isolation entre tenants (#22). Deux niveaux :
//   - API : un tenant ne peut ni lire, ni modifier, ni référencer les objets d'un autre ;
//   - SQL : avec le rôle applicatif, la RLS bloque tout accès hors du tenant
//     courant, même quand la requête « oublie » le filtre tenant_id.

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/andokevin/lockall/internal/db"
)

func TestIsolationAPI(t *testing.T) {
	c := newClient(t)
	a := c.seed("tenant-a")
	b := c.seed("tenant-b")

	// Lecture directe d'objets de B avec le tenant A : 404, comme un objet inexistant.
	for _, p := range []string{
		"/v1/zones/" + b.TanaCentre,
		"/v1/zones/" + b.TanaCentre + "/descendants",
		"/v1/zones/" + b.TanaCentre + "/ancestors",
		"/v1/users/" + b.Manager,
		"/v1/users/" + b.Manager + "/zones",
		"/v1/users/" + b.Manager + "/role-assignments",
		"/v1/users/" + b.Manager + "/effective-roles?zone_id=" + b.TanaCentre,
	} {
		t.Run("GET "+p, func(t *testing.T) { c.must(404, "GET", p, a.Tenant, nil) })
	}

	// Modifications d'objets de B depuis A.
	c.must(404, "PATCH", "/v1/zones/"+b.TanaCentre, a.Tenant, map[string]any{"name": "pwned"})
	c.must(404, "POST", "/v1/zones/"+b.TanaCentre+"/archive", a.Tenant, nil)
	c.must(404, "POST", "/v1/zones/"+b.Ivato+"/move", a.Tenant, map[string]any{"parent_id": b.Atsinanana})
	c.must(404, "PATCH", "/v1/users/"+b.Seller, a.Tenant, map[string]any{"status": "left"})
	c.must(404, "PATCH", "/v1/zone-types/"+b.TypeAgence, a.Tenant, map[string]any{"label": "pwned"})
	c.must(404, "DELETE", "/v1/zone-types/"+b.TypeAgence, a.Tenant, nil)

	// Références croisées : rattacher une zone de A sous une zone de B, etc.
	c.must(422, "POST", "/v1/zones", a.Tenant, map[string]any{"type_id": a.TypeAgence, "parent_id": b.Analamanga, "name": "Infiltrée"})
	c.must(422, "POST", "/v1/zones/"+a.Ivato+"/move", a.Tenant, map[string]any{"parent_id": b.Atsinanana})
	c.must(404, "POST", "/v1/users/"+a.Seller+"/zones", a.Tenant, map[string]any{"zone_id": b.TanaCentre})
	c.must(404, "POST", "/v1/role-assignments", a.Tenant, map[string]any{"user_id": a.Seller, "role_id": b.RoleManager, "zone_id": a.TanaCentre, "reason": "rôle d'un autre tenant"})
	c.must(404, "POST", "/v1/role-assignments", a.Tenant, map[string]any{"user_id": a.Seller, "role_id": a.RoleManager, "zone_id": b.TanaCentre, "reason": "zone d'un autre tenant"})
	c.must(404, "POST", "/v1/role-assignments", a.Tenant, map[string]any{"user_id": b.Seller, "role_id": a.RoleManager, "zone_id": a.TanaCentre, "reason": "utilisateur d'un autre tenant"})
	c.must(404, "POST", "/v1/role-assignments", a.Tenant, map[string]any{"user_id": a.Seller, "role_id": a.RoleManager, "zone_id": a.TanaCentre, "reason": "owner étranger", "owner_user_id": b.Manager})

	// Les listes ne contiennent que les objets du tenant.
	for _, u := range items(c.must(200, "GET", "/v1/users", a.Tenant, nil)) {
		if id(u) == b.Manager || id(u) == b.Seller {
			t.Fatal("tenant A lists a user of tenant B")
		}
	}
	// Rien n'a bougé chez B.
	if got := c.must(200, "GET", "/v1/zones/"+b.TanaCentre, b.Tenant, nil); got["name"] != "Tana Centre" || got["status"] != "active" {
		t.Fatalf("tenant B zone modified: %v", got)
	}
}

// systemTables : tables techniques qui portent un tenant_id mais sont lues par
// un worker tous tenants confondus, donc SANS RLS. Chaque exception doit être
// justifiée (ADR) et ne contenir que des identifiants : voir TestSystemTablesColumns.
var systemTables = map[string][]string{
	// Outbox de synchronisation IdP (ADR-0003) : identifiants et état technique uniquement.
	"idp_outbox": {"aggregate_id", "attempts", "created_at", "id", "kind", "last_error", "locked_until", "not_before", "processed_at", "tenant_id"},
}

// Tables portant des données de tenant : chacune doit être protégée par RLS.
func tenantTables(t *testing.T, ctx context.Context, conn *pgx.Conn) []string {
	rows, err := conn.Query(ctx, `
		SELECT c.relname FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_attribute a ON a.attrelid = c.oid AND a.attname = 'tenant_id' AND NOT a.attisdropped
		WHERE n.nspname = 'public' AND c.relkind = 'r' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	all, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, n := range all {
		if _, system := systemTables[n]; !system {
			names = append(names, n)
		}
	}
	if len(names) < 6 {
		t.Fatalf("only %d tenant tables found: %v", len(names), names)
	}
	return names
}

func TestRLSCatalog(t *testing.T) {
	c := newClient(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, c.db.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)

	for _, tbl := range tenantTables(t, ctx, conn) {
		t.Run(tbl, func(t *testing.T) {
			var enabled, forced bool
			var owner string
			var policies int
			err := conn.QueryRow(ctx, `
				SELECT c.relrowsecurity, c.relforcerowsecurity, pg_get_userbyid(c.relowner),
				       (SELECT count(*) FROM pg_policies p WHERE p.tablename = c.relname)
				FROM pg_class c WHERE c.relname = $1 AND c.relnamespace = 'public'::regnamespace`, tbl).
				Scan(&enabled, &forced, &owner, &policies)
			if err != nil {
				t.Fatal(err)
			}
			if !enabled || !forced || policies == 0 {
				t.Fatalf("RLS enabled=%v forced=%v policies=%d", enabled, forced, policies)
			}
			if owner == "fanalahidy_app" {
				t.Fatal("the application role must not own tables")
			}
		})
	}

	var super, bypass bool
	if err := conn.QueryRow(ctx, `SELECT rolsuper, rolbypassrls FROM pg_roles WHERE rolname = 'fanalahidy_app'`).Scan(&super, &bypass); err != nil {
		t.Fatal(err)
	}
	if super || bypass {
		t.Fatalf("fanalahidy_app must be NOSUPERUSER NOBYPASSRLS (super=%v bypass=%v)", super, bypass)
	}
}

func TestRLSRawSQL(t *testing.T) {
	c := newClient(t)
	a := c.seed("tenant-a")
	b := c.seed("tenant-b")
	ctx := context.Background()

	var tenantA, tenantB uuid.UUID
	for slug, dst := range map[string]*uuid.UUID{a.Tenant: &tenantA, b.Tenant: &tenantB} {
		got := c.must(200, "GET", "/admin/tenants/"+slug, "", nil)
		*dst = uuid.MustParse(id(got))
	}

	admin, err := pgx.Connect(ctx, c.db.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	tables := tenantTables(t, ctx, admin)

	// 1. Sans tenant positionné : aucune ligne, sur aucune table.
	t.Run("sans tenant", func(t *testing.T) {
		for _, tbl := range tables {
			var n int
			if err := c.db.App.QueryRow(ctx, "SELECT count(*) FROM "+tbl).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != 0 {
				t.Errorf("%s: %d rows visible without tenant", tbl, n)
			}
		}
	})

	// 2. Avec le tenant A et une requête qui « oublie » le WHERE tenant_id.
	t.Run("requêtes sans filtre", func(t *testing.T) {
		ctxA := db.WithTenant(ctx, tenantA)
		err := db.WithTenantTx(ctxA, c.db.App, func(tx pgx.Tx) error {
			for _, tbl := range tables {
				var foreign int
				if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+tbl+" WHERE tenant_id <> $1", tenantA).Scan(&foreign); err != nil {
					return err
				}
				if foreign != 0 {
					t.Errorf("%s: %d rows of another tenant visible", tbl, foreign)
				}
				tag, err := tx.Exec(ctx, "UPDATE "+tbl+" SET tenant_id = tenant_id WHERE tenant_id = $1", tenantB)
				if err != nil {
					return err
				}
				if tag.RowsAffected() != 0 {
					t.Errorf("%s: updated %d rows of tenant B", tbl, tag.RowsAffected())
				}
			}
			tag, err := tx.Exec(ctx, "DELETE FROM role_assignments WHERE tenant_id = $1", tenantB)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 0 {
				t.Errorf("deleted %d rows of tenant B", tag.RowsAffected())
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	// 3. INSERT avec le tenant_id de B depuis le contexte A : refusé par WITH CHECK.
	t.Run("insert étranger", func(t *testing.T) {
		ctxA := db.WithTenant(ctx, tenantA)
		err := db.WithTenantTx(ctxA, c.db.App, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO roles (tenant_id, key, name) VALUES ($1, 'intrus', 'Intrus')`, tenantB)
			return err
		})
		if !db.IsRLSViolation(err) {
			t.Fatalf("expected RLS violation, got %v", err)
		}
	})

	// 4. Le tenant ne fuit pas d'une transaction à l'autre sur la même connexion.
	t.Run("pas de fuite via le pool", func(t *testing.T) {
		conn, err := c.db.App.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Release()
		tx, err := conn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", tenantA.String()); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := conn.QueryRow(ctx, "SELECT count(*) FROM users").Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("%d users visible after the tenant transaction ended", n)
		}
	})

	// 5. Sans tenant dans le contexte Go, WithTenantTx refuse de s'exécuter.
	t.Run("contexte sans tenant", func(t *testing.T) {
		err := db.WithTenantTx(ctx, c.db.App, func(pgx.Tx) error { return nil })
		if !errors.Is(err, db.ErrNoTenant) {
			t.Fatalf("got %v, want ErrNoTenant", err)
		}
	})
}

// TestSystemTablesColumns verrouille le contenu des tables techniques sans RLS :
// ajouter une colonne (par exemple une donnée personnelle) fait échouer ce test
// et oblige à revoir la décision.
func TestSystemTablesColumns(t *testing.T) {
	c := newClient(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, c.db.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for tbl, want := range systemTables {
		rows, err := conn.Query(ctx, `SELECT column_name FROM information_schema.columns WHERE table_name = $1 ORDER BY column_name`, tbl)
		if err != nil {
			t.Fatal(err)
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s columns changed:\n got  %v\n want %v\nUne table sans RLS ne doit contenir que des identifiants.", tbl, got, want)
		}
	}
}
