package api_test

// Tests M2 : authentification OIDC des utilisateurs (#40, #41).

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/andokevin/lockall/internal/testutil"
)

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
