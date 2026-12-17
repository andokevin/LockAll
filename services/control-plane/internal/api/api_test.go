package api_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/andokevin/lockall/internal/testutil"
	"github.com/andokevin/lockall/services/control-plane/internal/api"
)

func TestHealthAndAuth(t *testing.T) {
	c := newClient(t)

	for _, p := range []string{"/healthz", "/readyz"} {
		res, err := http.Get(c.srv.URL + p)
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("%s: %v %v", p, err, res)
		}
		res.Body.Close()
	}

	cases := []struct{ name, header string }{
		{"sans jeton", ""},
		{"mauvais jeton", "Bearer nope"},
		{"mauvais schéma", "Basic " + devToken},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, _ := http.NewRequest("GET", c.srv.URL+"/admin/tenants", nil)
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != 401 {
				t.Fatalf("status %d, want 401", res.StatusCode)
			}
			if ct := res.Header.Get("Content-Type"); ct != "application/problem+json" {
				t.Fatalf("content-type %q", ct)
			}
		})
	}
}

func TestReadyzDatabaseDown(t *testing.T) {
	d := testutil.NewDB(t)
	srv := httptest.NewServer(api.New(d.App, devToken).Routes())
	defer srv.Close()
	d.App.Close()
	res, err := http.Get(srv.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 503 {
		t.Fatalf("readyz with closed pool: %d, want 503", res.StatusCode)
	}
}

func TestTenantValidation(t *testing.T) {
	c := newClient(t)
	cases := []struct {
		name  string
		body  any
		field string
	}{
		{"slug invalide", map[string]any{"slug": "Acme Corp!", "name": "Acme"}, "slug"},
		{"nom vide", map[string]any{"slug": "acme", "name": " "}, "name"},
		{"logo http", map[string]any{"slug": "acme", "name": "Acme", "branding": map[string]any{"logo_url": "http://x.mg/l.png"}}, "branding.logo_url"},
		{"couleur", map[string]any{"slug": "acme", "name": "Acme", "branding": map[string]any{"primary_color": "red"}}, "branding.primary_color"},
		{"gabarit inconnu", map[string]any{"slug": "acme", "name": "Acme", "template": "x"}, "template"},
		{"mot de passe court", map[string]any{"slug": "acme", "name": "Acme", "settings": map[string]any{"max_zone_depth": 3, "password_min_length": 6}}, "settings.password_min_length"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := c.must(422, "POST", "/admin/tenants", "", tc.body)
			errs, _ := b["errors"].(map[string]any)
			if _, ok := errs[tc.field]; !ok {
				t.Fatalf("expected error on %q, got %v", tc.field, b)
			}
		})
	}

	// Champ inconnu refusé (pas de mass assignment), corps invalide refusé.
	c.must(400, "POST", "/admin/tenants", "", map[string]any{"slug": "acme", "name": "Acme", "id": "x"})
	c.must(400, "POST", "/admin/tenants", "", "{not json")

	c.must(201, "POST", "/admin/tenants", "", map[string]any{"slug": "acme", "name": "Acme"})
	c.must(409, "POST", "/admin/tenants", "", map[string]any{"slug": "acme", "name": "Acme bis"})
	got := c.must(200, "GET", "/admin/tenants/acme", "", nil)
	if s := got["settings"].(map[string]any); s["mfa_required"] != true || s["max_zone_depth"].(float64) != 6 {
		t.Fatalf("default settings not applied: %v", s)
	}
	upd := c.must(200, "PATCH", "/admin/tenants/acme", "", map[string]any{"branding": map[string]any{"primary_color": "#0a7f3f"}})
	if upd["branding"].(map[string]any)["primary_color"] != "#0a7f3f" {
		t.Fatalf("branding not updated: %v", upd)
	}
	c.must(404, "GET", "/admin/tenants/nope", "", nil)
}

func TestTenantResolution(t *testing.T) {
	c := newClient(t)
	c.must(400, "GET", "/v1/zones", "", nil)
	c.must(400, "GET", "/v1/zones", "../etc", nil)
	c.must(404, "GET", "/v1/zones", "unknown", nil)
	c.must(201, "POST", "/admin/tenants", "", map[string]any{"slug": "acme", "name": "Acme"})
	c.must(200, "GET", "/v1/zones", "acme", nil)
	c.must(200, "PATCH", "/admin/tenants/acme", "", map[string]any{"status": "suspended"})
	c.must(403, "GET", "/v1/zones", "acme", nil)
}

func TestZoneTypes(t *testing.T) {
	c := newClient(t)
	c.must(201, "POST", "/admin/tenants", "", map[string]any{"slug": "ong", "name": "ONG", "settings": map[string]any{"max_zone_depth": 2, "password_min_length": 12}})
	prog := id(c.must(201, "POST", "/v1/zone-types", "ong", map[string]any{"key": "programme", "label": "Programme"}))
	site := c.must(201, "POST", "/v1/zone-types", "ong", map[string]any{"key": "site", "label": "Site", "parent_type_id": prog})
	if site["level"].(float64) != 2 {
		t.Fatalf("level: %v", site)
	}
	// Profondeur maximale configurée par le tenant.
	c.must(422, "POST", "/v1/zone-types", "ong", map[string]any{"key": "bureau", "label": "Bureau", "parent_type_id": id(site)})
	c.must(409, "POST", "/v1/zone-types", "ong", map[string]any{"key": "site", "label": "Doublon"})
	// Le parent est immuable : un PATCH avec parent_type_id est refusé (champ inconnu), donc pas de cycle possible.
	c.must(400, "PATCH", "/v1/zone-types/"+prog, "ong", map[string]any{"label": "Prog", "parent_type_id": id(site)})
	c.must(200, "PATCH", "/v1/zone-types/"+prog, "ong", map[string]any{"label": "Programme national"})
	// Un type utilisé ne peut pas être supprimé.
	c.must(409, "DELETE", "/v1/zone-types/"+prog, "ong", nil)
	c.must(204, "DELETE", "/v1/zone-types/"+id(site), "ong", nil)

	// Le parent d'un autre tenant est inconnu.
	w := c.seed("bfv")
	c.must(422, "POST", "/v1/zone-types", "ong", map[string]any{"key": "x", "label": "X", "parent_type_id": w.TypeAgence})
}

func TestZonesTreeAndMove(t *testing.T) {
	c := newClient(t)
	w := c.seed("bfv")

	desc := items(c.must(200, "GET", "/v1/zones/"+w.Analamanga+"/descendants", w.Tenant, nil))
	if len(desc) != 2 {
		t.Fatalf("Analamanga descendants = %d, want 2", len(desc))
	}
	anc := items(c.must(200, "GET", "/v1/zones/"+w.TanaCentre+"/ancestors", w.Tenant, nil))
	if len(anc) != 2 || id(anc[0]) != w.Country || id(anc[1]) != w.Analamanga {
		t.Fatalf("ancestors = %v", anc)
	}

	// Hiérarchie des types : une agence ne peut pas être racine ni sous une agence.
	c.must(422, "POST", "/v1/zones", w.Tenant, map[string]any{"type_id": w.TypeAgence, "name": "Orpheline"})
	c.must(422, "POST", "/v1/zones", w.Tenant, map[string]any{"type_id": w.TypeAgence, "parent_id": w.Ivato, "name": "Sous-agence"})

	// Interdit : déplacer une zone sous elle-même ou sous un descendant.
	c.must(422, "POST", "/v1/zones/"+w.Analamanga+"/move", w.Tenant, map[string]any{"parent_id": w.Analamanga})
	c.must(422, "POST", "/v1/zones/"+w.Country+"/move", w.Tenant, map[string]any{"parent_id": w.Ivato})
	// Interdit : une agence sous une autre agence (types incompatibles).
	c.must(422, "POST", "/v1/zones/"+w.Ivato+"/move", w.Tenant, map[string]any{"parent_id": w.Toamasina})

	// Déplacer Ivato vers Atsinanana.
	c.must(200, "POST", "/v1/zones/"+w.Ivato+"/move", w.Tenant, map[string]any{"parent_id": w.Atsinanana})
	desc = items(c.must(200, "GET", "/v1/zones/"+w.Atsinanana+"/descendants", w.Tenant, nil))
	if len(desc) != 2 {
		t.Fatalf("Atsinanana descendants after move = %d, want 2", len(desc))
	}

	// Ajouter une agence sous Analamanga puis déplacer toute la région : le sous-arbre suit.
	pays2 := c.must(201, "POST", "/v1/zones", w.Tenant, map[string]any{"type_id": typeOf(c, w, w.Country), "name": "Comores"})
	c.must(200, "POST", "/v1/zones/"+w.Analamanga+"/move", w.Tenant, map[string]any{"parent_id": id(pays2)})
	tc := c.must(200, "GET", "/v1/zones/"+w.TanaCentre, w.Tenant, nil)
	if !strings.HasPrefix(tc["path"].(string), pays2["path"].(string)+".") {
		t.Fatalf("Tana Centre path %v not under %v", tc["path"], pays2["path"])
	}

	// Renommer ne change pas le chemin.
	before := tc["path"]
	after := c.must(200, "PATCH", "/v1/zones/"+w.TanaCentre, w.Tenant, map[string]any{"name": "Antananarivo Centre"})
	if after["path"] != before {
		t.Fatal("rename changed the path")
	}

	// Archivage : impossible tant qu'il reste des enfants actifs.
	c.must(409, "POST", "/v1/zones/"+w.Analamanga+"/archive", w.Tenant, nil)
	c.must(200, "POST", "/v1/zones/"+w.TanaCentre+"/archive", w.Tenant, nil)
	c.must(200, "POST", "/v1/zones/"+w.Analamanga+"/archive", w.Tenant, nil)
	c.must(422, "POST", "/v1/zones", w.Tenant, map[string]any{"type_id": w.TypeAgence, "parent_id": w.Analamanga, "name": "Nouvelle"})

	c.must(404, "GET", "/v1/zones/not-a-uuid", w.Tenant, nil)
}

func typeOf(c *client, w world, zoneID string) string {
	return c.must(200, "GET", "/v1/zones/"+zoneID, w.Tenant, nil)["type_id"].(string)
}

func TestUsersAndMemberships(t *testing.T) {
	c := newClient(t)
	w := c.seed("bfv")

	c.must(422, "POST", "/v1/users", w.Tenant, map[string]any{"email": "pas-un-email", "display_name": "X"})
	c.must(409, "POST", "/v1/users", w.Tenant, map[string]any{"email": "RASOA@bfv.mg", "display_name": "Doublon"})
	// Le même e-mail est possible dans un autre tenant.
	c.seed("boa")
	c.must(201, "POST", "/v1/users", "boa", map[string]any{"email": "rasoa@bfv.mg", "display_name": "Rasoa (BOA)"})

	// Mass assignment : impossible de passer des rôles ou un id via PATCH.
	c.must(400, "PATCH", "/v1/users/"+w.Seller, w.Tenant, map[string]any{"roles": []string{"admin"}})
	c.must(422, "PATCH", "/v1/users/"+w.Seller, w.Tenant, map[string]any{"status": "god"})
	c.must(200, "PATCH", "/v1/users/"+w.Seller, w.Tenant, map[string]any{"display_name": "Rakoto Jean"})

	c.must(201, "POST", "/v1/users/"+w.Seller+"/zones", w.Tenant, map[string]any{"zone_id": w.TanaCentre})
	c.must(422, "POST", "/v1/users/"+w.Seller+"/zones", w.Tenant, map[string]any{"zone_id": w.Ivato, "kind": "temporary"})
	c.must(422, "POST", "/v1/users/"+w.Seller+"/zones", w.Tenant, map[string]any{"zone_id": w.Ivato, "valid_to": time.Now().Add(-time.Hour)})
	c.must(201, "POST", "/v1/users/"+w.Seller+"/zones", w.Tenant, map[string]any{"zone_id": w.Ivato, "kind": "temporary", "valid_to": time.Now().Add(2 * time.Second)})
	if n := len(items(c.must(200, "GET", "/v1/users/"+w.Seller+"/zones", w.Tenant, nil))); n != 2 {
		t.Fatalf("active memberships = %d, want 2", n)
	}
	time.Sleep(2500 * time.Millisecond)
	if n := len(items(c.must(200, "GET", "/v1/users/"+w.Seller+"/zones", w.Tenant, nil))); n != 1 {
		t.Fatalf("expired membership still returned: %d", n)
	}
}

func TestRolesInheritance(t *testing.T) {
	c := newClient(t)
	w := c.seed("bfv")

	c.must(422, "POST", "/v1/roles", w.Tenant, map[string]any{"key": "x", "name": "X", "permissions": []string{"DROP TABLE"}})

	// Raison obligatoire, le responsable ne peut pas être le bénéficiaire.
	c.must(422, "POST", "/v1/role-assignments", w.Tenant, map[string]any{"user_id": w.Manager, "role_id": w.RoleManager, "zone_id": w.Analamanga, "reason": ""})
	c.must(422, "POST", "/v1/role-assignments", w.Tenant, map[string]any{"user_id": w.Manager, "role_id": w.RoleManager, "zone_id": w.Analamanga, "reason": "Directrice régionale", "owner_user_id": w.Manager})

	// Rasoa : manager sur la région Analamanga (héritable).
	assign := c.must(201, "POST", "/v1/role-assignments", w.Tenant, map[string]any{
		"user_id": w.Manager, "role_id": w.RoleManager, "zone_id": w.Analamanga, "reason": "Directrice régionale", "owner_user_id": w.Seller})
	// Rakoto : vendeur à Tana Centre seulement, non héritable.
	c.must(201, "POST", "/v1/role-assignments", w.Tenant, map[string]any{
		"user_id": w.Seller, "role_id": w.RoleSeller, "zone_id": w.TanaCentre, "reason": "Vendeur agence", "inherit": false})

	eff := func(user, zone string) []map[string]any {
		return items(c.must(200, "GET", "/v1/users/"+user+"/effective-roles?zone_id="+zone, w.Tenant, nil))
	}
	cases := []struct {
		name       string
		user, zone string
		want       int
	}{
		{"manager sur sa région", w.Manager, w.Analamanga, 1},
		{"manager hérité sur une agence de sa région", w.Manager, w.TanaCentre, 1},
		{"manager hérité sur une autre agence de sa région", w.Manager, w.Ivato, 1},
		{"manager hors de sa région", w.Manager, w.Toamasina, 0},
		{"manager au-dessus de sa région", w.Manager, w.Country, 0},
		{"vendeur sur son agence", w.Seller, w.TanaCentre, 1},
		{"vendeur sur l'agence voisine", w.Seller, w.Ivato, 0},
		{"vendeur sur sa région", w.Seller, w.Analamanga, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := eff(tc.user, tc.zone); len(got) != tc.want {
				t.Fatalf("effective roles = %d, want %d (%v)", len(got), tc.want, got)
			}
		})
	}
	if e := eff(w.Manager, w.TanaCentre)[0]; e["inherited"] != true || e["from_zone_id"] != w.Analamanga {
		t.Fatalf("inheritance not explained: %v", e)
	}

	// Un utilisateur suspendu n'a plus de rôle effectif.
	c.must(200, "PATCH", "/v1/users/"+w.Seller, w.Tenant, map[string]any{"status": "suspended"})
	if n := len(eff(w.Seller, w.TanaCentre)); n != 0 {
		t.Fatal("suspended user still has effective roles")
	}

	// Fin d'une affectation : le rôle disparaît immédiatement, l'historique reste.
	c.must(200, "POST", "/v1/role-assignments/"+id(assign)+"/end", w.Tenant, nil)
	c.must(404, "POST", "/v1/role-assignments/"+id(assign)+"/end", w.Tenant, nil)
	if n := len(eff(w.Manager, w.Ivato)); n != 0 {
		t.Fatal("ended assignment still effective")
	}

	// Affectation avec date de fin : expire automatiquement.
	c.must(201, "POST", "/v1/role-assignments", w.Tenant, map[string]any{
		"user_id": w.Manager, "role_id": w.RoleManager, "zone_id": w.Toamasina, "reason": "Intérim 2 s",
		"valid_to": time.Now().Add(2 * time.Second)})
	if n := len(eff(w.Manager, w.Toamasina)); n != 1 {
		t.Fatal("temporary assignment not effective")
	}
	time.Sleep(2500 * time.Millisecond)
	if n := len(eff(w.Manager, w.Toamasina)); n != 0 {
		t.Fatal("expired assignment still effective")
	}
}
