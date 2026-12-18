package authentik_test

// Test d'intégration contre un vrai Authentik (docker compose).
//   AUTHENTIK_TEST_URL=http://authentik.localhost:9000 AUTHENTIK_TEST_TOKEN=<jeton API> go test ./internal/idp/authentik/
// Sans ces variables, le test est ignoré.

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/andokevin/lockall/internal/idp"
	"github.com/andokevin/lockall/internal/idp/authentik"
)

type env struct {
	url, token string
	a          *authentik.Adapter
}

func setup(t *testing.T) *env {
	t.Helper()
	u, tok := os.Getenv("AUTHENTIK_TEST_URL"), os.Getenv("AUTHENTIK_TEST_TOKEN")
	if u == "" || tok == "" {
		t.Skip("AUTHENTIK_TEST_URL / AUTHENTIK_TEST_TOKEN non définis")
	}
	a, err := authentik.New(authentik.Config{URL: u, Token: tok, AllowAppPasswords: true})
	if err != nil {
		t.Fatal(err)
	}
	return &env{url: strings.TrimRight(u, "/"), token: tok, a: a}
}

func (e *env) api(t *testing.T, method, path string, body any, out any) int {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = strings.NewReader(string(b))
	}
	req, _ := http.NewRequest(method, e.url+"/api/v3"+path, r)
	req.Header.Set("Authorization", "Bearer "+e.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if out != nil {
		_ = json.Unmarshal(raw, out)
	}
	return res.StatusCode
}

// appPassword crée un mot de passe d'application pour un utilisateur Authentik.
func (e *env) appPassword(t *testing.T, username string) string {
	t.Helper()
	var users struct {
		Results []struct {
			PK       int    `json:"pk"`
			Username string `json:"username"`
		} `json:"results"`
	}
	e.api(t, "GET", "/core/users/?username="+url.QueryEscape(username), nil, &users)
	if len(users.Results) != 1 {
		t.Fatalf("user %s not found", username)
	}
	ident := "test-" + hex.EncodeToString(randBytes(6))
	if s := e.api(t, "POST", "/core/tokens/", map[string]any{
		"identifier": ident, "intent": "app_password", "user": users.Results[0].PK,
		"expiring": true, "expires": time.Now().Add(time.Hour).Format(time.RFC3339),
	}, nil); s != 201 {
		t.Fatalf("create app password: %d", s)
	}
	t.Cleanup(func() { e.api(t, "DELETE", "/core/tokens/"+ident+"/", nil, nil) })
	var key struct {
		Key string `json:"key"`
	}
	e.api(t, "GET", "/core/tokens/"+ident+"/view_key/", nil, &key)
	return key.Key
}

// requestToken demande un jeton client_credentials ; renvoie le code HTTP et le payload décodé.
func (e *env) requestToken(t *testing.T, clientID, username, password string) (int, map[string]any) {
	t.Helper()
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {clientID},
		"username": {username}, "password": {password}, "scope": {"openid email profile " + authentik.Scope}}
	res, err := http.PostForm(e.url+"/application/o/token/", form)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var tr struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.NewDecoder(res.Body).Decode(&tr)
	if res.StatusCode != 200 {
		return res.StatusCode, nil
	}
	parts := strings.Split(tr.AccessToken, ".")
	raw, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var claims map[string]any
	_ = json.Unmarshal(raw, &claims)
	return 200, claims
}

func randBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

func TestAuthentikAdapter(t *testing.T) {
	e := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	suffix := hex.EncodeToString(randBytes(3))
	specA := idp.TenantSpec{ID: uuid.New(), Slug: "it-a-" + suffix, Name: "IT A", PrimaryColor: "#0a7f3f",
		RedirectURIs: []string{"http://localhost:8085/callback"}}
	specB := idp.TenantSpec{ID: uuid.New(), Slug: "it-b-" + suffix, Name: "IT B", RedirectURIs: []string{"http://localhost:8085/callback"}}
	t.Cleanup(func() {
		_ = e.a.DeprovisionTenant(context.Background(), specA.Slug)
		_ = e.a.DeprovisionTenant(context.Background(), specB.Slug)
	})

	// Provisionnement idempotent.
	var infoA idp.TenantInfo
	for i := 0; i < 2; i++ {
		var err error
		if infoA, err = e.a.ProvisionTenant(ctx, specA); err != nil {
			t.Fatalf("provision A (run %d): %v", i, err)
		}
	}
	if _, err := e.a.ProvisionTenant(ctx, specB); err != nil {
		t.Fatalf("provision B: %v", err)
	}
	if want := e.url + "/application/o/fanalahidy-" + specA.Slug + "/"; infoA.Issuer != want {
		t.Fatalf("issuer = %q, want %q", infoA.Issuer, want)
	}
	var apps struct {
		Results []any `json:"results"`
	}
	e.api(t, "GET", "/core/applications/?slug=fanalahidy-"+specA.Slug, nil, &apps)
	if len(apps.Results) != 1 {
		t.Fatalf("applications for A: %d, want exactly 1", len(apps.Results))
	}

	zone := uuid.New()
	user := idp.UserSpec{ID: uuid.New(), TenantID: specA.ID, TenantSlug: specA.Slug, Email: "rasoa@it.mg",
		DisplayName: "Rasoa", Active: true, Claims: idp.Claims{TenantID: specA.ID, TenantSlug: specA.Slug, RightsVersion: 3,
			Zones: []idp.ZoneClaim{{ZoneID: zone, Path: "a.b", Roles: []string{"manager"}, Inherit: true}}}}
	user.Claims.UserID = user.ID
	for i := 0; i < 2; i++ {
		if err := e.a.UpsertUser(ctx, user); err != nil {
			t.Fatalf("upsert (run %d): %v", i, err)
		}
	}
	t.Cleanup(func() {
		var users struct {
			Results []struct {
				PK int `json:"pk"`
			} `json:"results"`
		}
		e.api(t, "GET", "/core/users/?username="+url.QueryEscape(user.Username()), nil, &users)
		for _, u := range users.Results {
			e.api(t, "DELETE", fmt.Sprintf("/core/users/%d/", u.PK), nil, nil)
		}
	})

	pw := e.appPassword(t, user.Username())

	t.Run("jeton du tenant A avec les zone claims", func(t *testing.T) {
		status, claims := e.requestToken(t, infoA.ClientID, user.Username(), pw)
		if status != 200 {
			t.Fatalf("token status %d", status)
		}
		if claims["iss"] != infoA.Issuer || claims["aud"] != infoA.ClientID {
			t.Fatalf("iss/aud = %v / %v", claims["iss"], claims["aud"])
		}
		f, _ := claims["fanalahidy"].(map[string]any)
		if f["tid"] != specA.ID.String() || f["uid"] != user.ID.String() || f["zv"].(float64) != 3 {
			t.Fatalf("fanalahidy claims = %v", f)
		}
		zones, _ := f["zones"].([]any)
		if len(zones) != 1 || zones[0].(map[string]any)["z"] != zone.String() {
			t.Fatalf("zones = %v", zones)
		}
	})

	t.Run("un utilisateur de A ne peut pas obtenir de jeton pour B", func(t *testing.T) {
		if status, _ := e.requestToken(t, authentik.AppSlug(specB.Slug), user.Username(), pw); status == 200 {
			t.Fatal("user of tenant A obtained a token for tenant B")
		}
	})

	t.Run("utilisateur désactivé : plus de jeton", func(t *testing.T) {
		if err := e.a.DisableUser(ctx, user); err != nil {
			t.Fatal(err)
		}
		if status, _ := e.requestToken(t, infoA.ClientID, user.Username(), pw); status == 200 {
			t.Fatal("disabled user obtained a token")
		}
	})
}
