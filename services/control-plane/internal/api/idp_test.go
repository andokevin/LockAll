package api_test

// Tests M2 : synchronisation vers l'IdP (#36, #38) et authentification OIDC
// des utilisateurs (#40, #41).

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/andokevin/lockall/internal/idp"
	"github.com/andokevin/lockall/internal/testutil"
	"github.com/andokevin/lockall/services/control-plane/internal/idpsync"
)

// drain traite l'outbox jusqu'à ce qu'il n'y ait plus rien d'exécutable.
func drain(t *testing.T, w *idpsync.Worker) {
	t.Helper()
	for i := 0; i < 50; i++ {
		n, err := w.ProcessBatch(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			return
		}
	}
	t.Fatal("outbox never drained")
}

func (c *client) admin(t *testing.T) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), c.db.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	return conn
}

func TestIdPSyncWorker(t *testing.T) {
	c := newClient(t)
	fake := idp.NewFake()
	w := &idpsync.Worker{Pool: c.db.App, Adapter: fake, RedirectURIs: []string{"http://localhost:8085/callback"}}
	admin := c.admin(t)
	ctx := context.Background()

	wd := c.seed("bfv")
	drain(t, w)

	if _, ok := fake.Tenant("bfv"); !ok {
		t.Fatal("tenant not provisioned in the IdP")
	}
	tn := c.must(200, "GET", "/admin/tenants/bfv", "", nil)
	if st := tn["idp"].(map[string]any); st["status"] != "ready" || st["client_id"] != "fanalahidy-bfv" {
		t.Fatalf("tenant idp state = %v", st)
	}
	manager := uuid.MustParse(wd.Manager)
	u, ok := fake.User(manager)
	if !ok || !u.Active || u.Username() != "bfv.rasoa@bfv.mg" || len(u.Claims.Zones) != 0 {
		t.Fatalf("user projection = %+v", u)
	}

	t.Run("affectation → zone claims", func(t *testing.T) {
		c.must(201, "POST", "/v1/role-assignments", "bfv", map[string]any{
			"user_id": wd.Manager, "role_id": wd.RoleManager, "zone_id": wd.Analamanga, "reason": "Directrice régionale"})
		drain(t, w)
		u, _ := fake.User(manager)
		if len(u.Claims.Zones) != 1 || u.Claims.Zones[0].ZoneID.String() != wd.Analamanga ||
			u.Claims.Zones[0].Roles[0] != "manager" || !u.Claims.Zones[0].Inherit {
			t.Fatalf("zone claims = %+v", u.Claims.Zones)
		}
		if u.Claims.TenantSlug != "bfv" || u.Claims.UserID != manager || u.Claims.RightsVersion < 2 {
			t.Fatalf("claims = %+v", u.Claims)
		}
	})

	t.Run("déplacement de zone → chemins mis à jour", func(t *testing.T) {
		before, _ := fake.User(manager)
		pays2 := c.must(201, "POST", "/v1/zones", "bfv", map[string]any{"type_id": typeOf(c, wd, wd.Country), "name": "Comores"})
		c.must(200, "POST", "/v1/zones/"+wd.Analamanga+"/move", "bfv", map[string]any{"parent_id": id(pays2)})
		drain(t, w)
		after, _ := fake.User(manager)
		if after.Claims.Zones[0].Path == before.Claims.Zones[0].Path || after.Claims.RightsVersion <= before.Claims.RightsVersion {
			t.Fatalf("claims not refreshed after move: %+v → %+v", before.Claims, after.Claims)
		}
	})

	t.Run("expiration d'un droit temporaire", func(t *testing.T) {
		c.must(201, "POST", "/v1/role-assignments", "bfv", map[string]any{
			"user_id": wd.Seller, "role_id": wd.RoleSeller, "zone_id": wd.Toamasina, "reason": "Intérim",
			"valid_to": time.Now().Add(2 * time.Second)})
		drain(t, w)
		seller := uuid.MustParse(wd.Seller)
		u, _ := fake.User(seller)
		if len(u.Claims.Zones) != 1 {
			t.Fatalf("temporary right not projected: %+v", u.Claims.Zones)
		}
		zv := u.Claims.RightsVersion
		time.Sleep(3500 * time.Millisecond)
		drain(t, w)
		u, _ = fake.User(seller)
		if len(u.Claims.Zones) != 0 || u.Claims.RightsVersion <= zv {
			t.Fatalf("expired right still projected or zv not bumped: %+v", u.Claims)
		}
	})

	t.Run("suspension → compte désactivé et sessions révoquées", func(t *testing.T) {
		c.must(200, "PATCH", "/v1/users/"+wd.Seller, "bfv", map[string]any{"status": "suspended"})
		drain(t, w)
		seller := uuid.MustParse(wd.Seller)
		u, _ := fake.User(seller)
		if u.Active || fake.Revoked[seller] == 0 {
			t.Fatalf("suspended user still active in IdP: %+v", u)
		}
	})

	t.Run("panne de l'IdP → retry avec backoff", func(t *testing.T) {
		fake.FailNext = errors.New("idp down")
		c.must(200, "PATCH", "/v1/users/"+wd.Manager, "bfv", map[string]any{"display_name": "Rasoa R."})
		if _, err := w.ProcessBatch(ctx); err != nil {
			t.Fatal(err)
		}
		var attempts int
		var lastErr *string
		if err := admin.QueryRow(ctx, `SELECT attempts, last_error FROM idp_outbox WHERE processed_at IS NULL AND kind = 'user.sync' ORDER BY id DESC LIMIT 1`).
			Scan(&attempts, &lastErr); err != nil {
			t.Fatal(err)
		}
		if attempts != 1 || lastErr == nil || *lastErr != "idp down" {
			t.Fatalf("attempts=%d last_error=%v", attempts, lastErr)
		}
		// Le backoff a reporté l'événement : on l'avance pour le test.
		if _, err := admin.Exec(ctx, `UPDATE idp_outbox SET not_before = now() WHERE processed_at IS NULL`); err != nil {
			t.Fatal(err)
		}
		drain(t, w)
		if u, _ := fake.User(manager); u.DisplayName != "Rasoa R." {
			t.Fatalf("retry did not apply the change: %+v", u)
		}
	})

	t.Run("utilisateur synchronisé seulement quand le tenant est prêt", func(t *testing.T) {
		c.must(201, "POST", "/admin/tenants", "", map[string]any{"slug": "boa", "name": "BOA"})
		if _, err := admin.Exec(ctx, `UPDATE idp_outbox SET not_before = now() + interval '1 hour' WHERE kind = 'tenant.provision' AND processed_at IS NULL`); err != nil {
			t.Fatal(err)
		}
		u := c.must(201, "POST", "/v1/users", "boa", map[string]any{"email": "a@boa.mg", "display_name": "A"})
		drain(t, w)
		if _, ok := fake.User(uuid.MustParse(id(u))); ok {
			t.Fatal("user projected before its tenant was provisioned")
		}
		if _, err := admin.Exec(ctx, `UPDATE idp_outbox SET not_before = now() WHERE processed_at IS NULL`); err != nil {
			t.Fatal(err)
		}
		drain(t, w)
		time.Sleep(2100 * time.Millisecond) // l'utilisateur a été reporté de 2 s
		drain(t, w)
		if _, ok := fake.User(uuid.MustParse(id(u))); !ok {
			t.Fatal("user not projected once the tenant is ready")
		}
	})
}

// oidcTenant prépare un tenant dont l'IdP est l'émetteur factice.
func oidcTenant(t *testing.T, c *client, iss *testutil.Issuer, slug string) (uuid.UUID, world) {
	t.Helper()
	w := c.seed(slug)
	admin := c.admin(t)
	var tid uuid.UUID
	if err := admin.QueryRow(context.Background(), `
		UPDATE tenants SET idp_status = 'ready', idp_issuer = $2, idp_client_id = $3 WHERE slug = $1 RETURNING id`,
		slug, iss.URL, "fanalahidy-"+slug).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	return tid, w
}

func (c *client) doToken(method, path, tenant, token string) resp {
	c.t.Helper()
	return c.doAuth(method, path, tenant, "Bearer "+token, nil)
}

func TestOIDCAuthentication(t *testing.T) {
	c := newClient(t)
	iss := testutil.NewIssuer(t)
	tidA, a := oidcTenant(t, c, iss, "bfv")
	tidB, b := oidcTenant(t, c, iss, "boa")
	userA := uuid.MustParse(a.Manager)
	tokA := iss.Sign(iss.AccessClaims("fanalahidy-bfv", tidA, "bfv", userA))

	t.Run("jeton valide → /v1/me", func(t *testing.T) {
		r := c.doToken("GET", "/v1/me", "bfv", tokA)
		if r.Status != 200 {
			t.Fatalf("status %d: %s", r.Status, r.Raw)
		}
		p := r.Body["principal"].(map[string]any)
		if p["kind"] != "user" || p["user_id"] != a.Manager || p["tenant"] != "bfv" || r.Body["claims_fresh"] != true {
			t.Fatalf("me = %v", r.Body)
		}
	})

	t.Run("droits modifiés → claims périmés détectés", func(t *testing.T) {
		c.must(201, "POST", "/v1/role-assignments", "bfv", map[string]any{
			"user_id": a.Manager, "role_id": a.RoleManager, "zone_id": a.Analamanga, "reason": "Directrice"})
		if r := c.doToken("GET", "/v1/me", "bfv", tokA); r.Body["claims_fresh"] != false {
			t.Fatalf("stale claims not detected: %v", r.Body)
		}
	})

	t.Run("changement de tenant via X-Tenant", func(t *testing.T) {
		if r := c.doToken("GET", "/v1/me", "boa", tokA); r.Status != 401 {
			t.Fatalf("token of bfv accepted on boa: %d", r.Status)
		}
	})

	t.Run("jeton émis pour B rejoué sur A", func(t *testing.T) {
		tokB := iss.Sign(iss.AccessClaims("fanalahidy-boa", tidB, "boa", uuid.MustParse(b.Manager)))
		if r := c.doToken("GET", "/v1/me", "bfv", tokB); r.Status != 401 {
			t.Fatalf("status %d", r.Status)
		}
	})

	t.Run("utilisateur d'un autre tenant avec le tid de A", func(t *testing.T) {
		forged := iss.Sign(iss.AccessClaims("fanalahidy-bfv", tidA, "bfv", uuid.MustParse(b.Manager)))
		if r := c.doToken("GET", "/v1/me", "bfv", forged); r.Status != 401 {
			t.Fatalf("status %d", r.Status)
		}
	})

	t.Run("routes d'administration interdites aux utilisateurs", func(t *testing.T) {
		for _, p := range []string{"/v1/zones", "/v1/users", "/v1/roles"} {
			if r := c.doToken("GET", p, "bfv", tokA); r.Status != 403 {
				t.Fatalf("%s: status %d, want 403", p, r.Status)
			}
		}
		if r := c.doToken("GET", "/admin/tenants", "", tokA); r.Status != 401 {
			t.Fatalf("/admin with user token: %d", r.Status)
		}
	})

	t.Run("tenant inconnu : 401, pas d'énumération", func(t *testing.T) {
		if r := c.doToken("GET", "/v1/me", "inconnu", tokA); r.Status != 401 {
			t.Fatalf("status %d", r.Status)
		}
	})

	t.Run("utilisateur suspendu", func(t *testing.T) {
		c.must(200, "PATCH", "/v1/users/"+a.Manager, "bfv", map[string]any{"status": "suspended"})
		if r := c.doToken("GET", "/v1/me", "bfv", tokA); r.Status != 401 {
			t.Fatalf("suspended user accepted: %d", r.Status)
		}
	})

	t.Run("tenant dont l'IdP n'est pas prêt", func(t *testing.T) {
		if _, err := c.admin(t).Exec(context.Background(), `UPDATE tenants SET idp_status = 'pending' WHERE slug = 'boa'`); err != nil {
			t.Fatal(err)
		}
		tokB := iss.Sign(iss.AccessClaims("fanalahidy-boa", tidB, "boa", uuid.MustParse(b.Seller)))
		if r := c.doToken("GET", "/v1/me", "boa", tokB); r.Status != 401 {
			t.Fatalf("status %d", r.Status)
		}
	})
}
