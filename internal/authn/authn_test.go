package authn_test

// Tests d'attaque sur la validation des jetons (#41). Chaque cas forge un
// jeton malveillant et vérifie qu'il est refusé.

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/andokevin/lockall/internal/authn"
	"github.com/andokevin/lockall/internal/testutil"
)

const aud = "fanalahidy-bfv"

type fixture struct {
	iss      *testutil.Issuer
	v        *authn.Verifier
	tenant   uuid.UUID
	user     uuid.UUID
	expected authn.Expectation
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{iss: testutil.NewIssuer(t), v: authn.NewVerifier(), tenant: uuid.New(), user: uuid.New()}
	f.expected = authn.Expectation{Issuer: f.iss.URL, Audience: aud, TenantID: f.tenant, TenantSlug: "bfv"}
	return f
}

func (f *fixture) claims() jwt.MapClaims {
	return f.iss.AccessClaims(aud, f.tenant, "bfv", f.user)
}

func (f *fixture) verify(raw string) (*authn.Principal, error) {
	return f.v.Verify(context.Background(), raw, f.expected)
}

func TestValidToken(t *testing.T) {
	f := newFixture(t)
	p, err := f.verify(f.iss.Sign(f.claims()))
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != authn.KindUser || p.UserID != f.user || p.TenantID != f.tenant || len(p.Zones) != 1 || p.Zones[0].Roles[0] != "manager" {
		t.Fatalf("principal = %+v", p)
	}
}

// with renvoie une copie des claims valides modifiée par fn.
func (f *fixture) with(fn func(c jwt.MapClaims)) jwt.MapClaims {
	c := f.claims()
	fn(c)
	return c
}

func tamperPayload(raw string, fn func(string) string) string {
	parts := strings.Split(raw, ".")
	payload, _ := base64.RawURLEncoding.DecodeString(parts[1])
	parts[1] = base64.RawURLEncoding.EncodeToString([]byte(fn(string(payload))))
	return strings.Join(parts, ".")
}

func TestForgedTokensAreRejected(t *testing.T) {
	f := newFixture(t)
	key, kid := f.iss.ActiveKey()
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	pubPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: must(x509.MarshalPKIXPublicKey(&key.PublicKey))})
	valid := f.iss.Sign(f.claims())
	now := time.Now()

	cases := []struct {
		name  string
		token string
	}{
		{"alg none", testutil.SignJWT(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, kid, f.claims())},
		{"confusion RS256→HS256 (clé publique comme secret)", testutil.SignJWT(jwt.SigningMethodHS256, pubPEM, kid, f.claims())},
		{"HS256 avec un secret quelconque", testutil.SignJWT(jwt.SigningMethodHS256, []byte("secret"), kid, f.claims())},
		{"signature altérée", valid[:len(valid)-4] + "AAAA"},
		{"signature retirée", valid[:strings.LastIndex(valid, ".")+1]},
		{"payload modifié (tenant)", tamperPayload(valid, func(p string) string { return strings.Replace(p, f.tenant.String(), uuid.NewString(), 1) })},
		{"payload modifié (rôle admin)", tamperPayload(valid, func(p string) string { return strings.Replace(p, "manager", "admin", 1) })},
		{"clé inconnue (kid inconnu)", testutil.SignJWT(jwt.SigningMethodRS256, other, "unknown-kid", f.claims())},
		{"autre clé avec le kid de l'émetteur", testutil.SignJWT(jwt.SigningMethodRS256, other, kid, f.claims())},
		{"expiré", f.iss.Sign(f.with(func(c jwt.MapClaims) {
			c["iat"], c["exp"] = now.Add(-10*time.Minute).Unix(), now.Add(-5*time.Minute).Unix()
		}))},
		{"pas encore valide (nbf)", f.iss.Sign(f.with(func(c jwt.MapClaims) { c["nbf"] = now.Add(10 * time.Minute).Unix() }))},
		{"iat dans le futur", f.iss.Sign(f.with(func(c jwt.MapClaims) {
			c["iat"], c["exp"] = now.Add(10*time.Minute).Unix(), now.Add(15*time.Minute).Unix()
		}))},
		{"iat absent", f.iss.Sign(f.with(func(c jwt.MapClaims) { delete(c, "iat") }))},
		{"durée de vie excessive (24 h)", f.iss.Sign(f.with(func(c jwt.MapClaims) { c["exp"] = now.Add(24 * time.Hour).Unix() }))},
		{"mauvais émetteur", f.iss.Sign(f.with(func(c jwt.MapClaims) { c["iss"] = "https://evil.example/application/o/test/" }))},
		{"mauvaise audience", f.iss.Sign(f.with(func(c jwt.MapClaims) { c["aud"] = "fanalahidy-autre" }))},
		{"azp d'un autre client", f.iss.Sign(f.with(func(c jwt.MapClaims) { c["azp"] = "fanalahidy-autre" }))},
		{"ID token présenté comme access token", f.iss.Sign(f.with(func(c jwt.MapClaims) { delete(c, "scope"); delete(c, "azp") }))},
		{"jeton d'un autre tenant", f.iss.Sign(f.iss.AccessClaims(aud, uuid.New(), "bfv", f.user))},
		{"slug de tenant différent", f.iss.Sign(f.iss.AccessClaims(aud, f.tenant, "boa", f.user))},
		{"claims fanalahidy absents", f.iss.Sign(f.with(func(c jwt.MapClaims) { delete(c, "fanalahidy") }))},
		{"uid absent", f.iss.Sign(f.with(func(c jwt.MapClaims) {
			c["fanalahidy"].(map[string]any)["uid"] = uuid.Nil.String()
		}))},
		{"jeton surdimensionné", f.iss.Sign(f.with(func(c jwt.MapClaims) { c["pad"] = strings.Repeat("x", 10_000) }))},
		{"chaîne arbitraire", "not.a.jwt"},
		{"vide", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := f.verify(tc.token)
			if err == nil {
				t.Fatalf("forged token accepted: %+v", p)
			}
			t.Logf("refusé : %v", err)
		})
	}
}

func TestKeyRotation(t *testing.T) {
	f := newFixture(t)
	if _, err := f.verify(f.iss.Sign(f.claims())); err != nil {
		t.Fatal(err)
	}
	// Nouvelle clé côté IdP : le JWKS est rechargé automatiquement (kid inconnu).
	f.iss.Rotate()
	if _, err := f.verify(f.iss.Sign(f.claims())); err != nil {
		t.Fatalf("token signed with rotated key rejected: %v", err)
	}
}

func TestIssuerUnavailableFailsClosed(t *testing.T) {
	f := newFixture(t)
	tok := f.iss.Sign(f.claims())
	f.iss.Server.Close()
	if _, err := f.verify(tok); err == nil {
		t.Fatal("token accepted while the issuer is unreachable and never cached")
	}
}

func TestInvalidTokenErrorType(t *testing.T) {
	f := newFixture(t)
	_, err := f.verify(testutil.SignJWT(jwt.SigningMethodHS256, []byte("x"), "", f.claims()))
	if !errors.Is(err, authn.ErrInvalidToken) {
		t.Fatalf("err = %v, want ErrInvalidToken", err)
	}
}

func TestBearerToken(t *testing.T) {
	cases := map[string]bool{"Bearer abc": true, "bearer abc": true, "Basic abc": false, "Bearer": false, "Bearer a b": false, "": false}
	for h, ok := range cases {
		if _, got := authn.BearerToken(h); got != ok {
			t.Errorf("%q: got %v want %v", h, got, ok)
		}
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
