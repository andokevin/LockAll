package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/andokevin/lockall/internal/testutil"
	"github.com/andokevin/lockall/services/control-plane/internal/api"
)

const devToken = "test-dev-token-0123456789abcdef0123456789"

type client struct {
	t   *testing.T
	srv *httptest.Server
	db  *testutil.DB
}

func newClient(t *testing.T) *client {
	t.Helper()
	d := testutil.NewDB(t)
	srv := httptest.NewServer(api.New(d.App, devToken).Routes())
	t.Cleanup(srv.Close)
	return &client{t: t, srv: srv, db: d}
}

type resp struct {
	Status int
	Body   map[string]any
	Raw    string
}

// do envoie une requête avec le jeton opérateur ; tenant vide = pas d'en-tête X-Tenant.
func (c *client) do(method, path, tenant string, body any) resp {
	c.t.Helper()
	return c.doAuth(method, path, tenant, "Bearer "+devToken, body)
}

// doAuth envoie une requête avec l'en-tête Authorization donné.
func (c *client) doAuth(method, path, tenant, authorization string, body any) resp {
	c.t.Helper()
	var r io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		r = bytes.NewBufferString(b)
	default:
		buf, _ := json.Marshal(b)
		r = bytes.NewBuffer(buf)
	}
	req, _ := http.NewRequest(method, c.srv.URL+path, r)
	req.Header.Set("Authorization", authorization)
	req.Header.Set("Content-Type", "application/json")
	if tenant != "" {
		req.Header.Set(api.TenantHeader, tenant)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	out := resp{Status: res.StatusCode, Raw: string(raw)}
	_ = json.Unmarshal(raw, &out.Body)
	return out
}

// must vérifie le code attendu et renvoie le corps.
func (c *client) must(want int, method, path, tenant string, body any) map[string]any {
	c.t.Helper()
	r := c.do(method, path, tenant, body)
	if r.Status != want {
		c.t.Fatalf("%s %s: status %d, want %d — %s", method, path, r.Status, want, r.Raw)
	}
	return r.Body
}

func id(m map[string]any) string { s, _ := m["id"].(string); return s }

func items(m map[string]any) []map[string]any {
	raw, _ := m["items"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, it := range raw {
		out = append(out, it.(map[string]any))
	}
	return out
}

// world est un jeu de données : un tenant « banque » avec un arbre de zones.
type world struct {
	Tenant                          string
	Country, Analamanga, Atsinanana string
	TanaCentre, Ivato, Toamasina    string
	TypeAgence                      string
	Manager, Seller                 string
	RoleManager, RoleSeller         string
}

func (c *client) seed(slug string) world {
	c.t.Helper()
	w := world{Tenant: slug}
	c.must(201, "POST", "/admin/tenants", "", map[string]any{"slug": slug, "name": "Banque " + slug, "template": "banque"})
	types := map[string]string{}
	for _, zt := range items(c.must(200, "GET", "/v1/zone-types", slug, nil)) {
		types[zt["key"].(string)] = zt["id"].(string)
	}
	w.TypeAgence = types["agence"]
	zone := func(typ, parent, name string) string {
		body := map[string]any{"type_id": types[typ], "name": name}
		if parent != "" {
			body["parent_id"] = parent
		}
		return id(c.must(201, "POST", "/v1/zones", slug, body))
	}
	w.Country = zone("pays", "", "Madagascar")
	w.Analamanga = zone("region", w.Country, "Analamanga")
	w.Atsinanana = zone("region", w.Country, "Atsinanana")
	w.TanaCentre = zone("agence", w.Analamanga, "Tana Centre")
	w.Ivato = zone("agence", w.Analamanga, "Ivato")
	w.Toamasina = zone("agence", w.Atsinanana, "Toamasina")

	w.RoleManager = id(c.must(201, "POST", "/v1/roles", slug, map[string]any{
		"key": "manager", "name": "Manager", "permissions": []string{"sales:read", "sales:approve"}}))
	w.RoleSeller = id(c.must(201, "POST", "/v1/roles", slug, map[string]any{
		"key": "seller", "name": "Vendeur", "permissions": []string{"sales:read", "sales:create"}}))
	w.Manager = id(c.must(201, "POST", "/v1/users", slug, map[string]any{"email": "rasoa@" + slug + ".mg", "display_name": "Rasoa"}))
	w.Seller = id(c.must(201, "POST", "/v1/users", slug, map[string]any{"email": "rakoto@" + slug + ".mg", "display_name": "Rakoto"}))
	return w
}
