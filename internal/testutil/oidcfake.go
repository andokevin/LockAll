package testutil

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Issuer est un émetteur OIDC factice (découverte + JWKS) pour les tests,
// capable d'émettre des jetons valides et de forger des jetons malveillants.
type Issuer struct {
	Server *httptest.Server
	URL    string // émetteur, avec « / » final comme Authentik

	mu   sync.Mutex
	keys []signingKey // la première est la clé active
}

type signingKey struct {
	kid string
	key *rsa.PrivateKey
}

// NewIssuer démarre un émetteur factice.
func NewIssuer(t testing.TB) *Issuer {
	t.Helper()
	iss := &Issuer{}
	iss.Rotate()
	mux := http.NewServeMux()
	iss.Server = httptest.NewServer(mux)
	iss.URL = iss.Server.URL + "/application/o/test/"
	mux.HandleFunc("/application/o/test/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                iss.URL,
			"jwks_uri":                              iss.URL + "jwks/",
			"authorization_endpoint":                iss.Server.URL + "/application/o/authorize/",
			"token_endpoint":                        iss.Server.URL + "/application/o/token/",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/application/o/test/jwks/", func(w http.ResponseWriter, _ *http.Request) {
		iss.mu.Lock()
		defer iss.mu.Unlock()
		set := jose.JSONWebKeySet{}
		for _, k := range iss.keys {
			set.Keys = append(set.Keys, jose.JSONWebKey{Key: &k.key.PublicKey, KeyID: k.kid, Algorithm: "RS256", Use: "sig"})
		}
		_ = json.NewEncoder(w).Encode(set)
	})
	t.Cleanup(iss.Server.Close)
	return iss
}

// Rotate génère une nouvelle clé active ; l'ancienne reste publiée.
func (i *Issuer) Rotate() {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	i.keys = append([]signingKey{{kid: uuid.NewString(), key: k}}, i.keys...)
}

// ActiveKey renvoie la clé privée active et son kid.
func (i *Issuer) ActiveKey() (*rsa.PrivateKey, string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.keys[0].key, i.keys[0].kid
}

// AccessClaims renvoie les claims d'un access token valide, au format Authentik.
func (i *Issuer) AccessClaims(audience string, tenantID uuid.UUID, tenantSlug string, userID uuid.UUID) jwt.MapClaims {
	now := time.Now()
	return jwt.MapClaims{
		"iss":       i.URL,
		"sub":       uuid.NewString(),
		"aud":       audience,
		"azp":       audience,
		"iat":       now.Unix(),
		"exp":       now.Add(5 * time.Minute).Unix(),
		"auth_time": now.Unix(),
		"jti":       uuid.NewString(),
		"scope":     "openid email profile fanalahidy",
		"acr":       "goauthentik.io/providers/oauth2/default",
		"fanalahidy": map[string]any{
			"tid": tenantID.String(), "tenant": tenantSlug, "uid": userID.String(), "zv": 1,
			"zones": []map[string]any{{"z": uuid.NewString(), "p": "a.b", "r": []string{"manager"}, "i": true}},
		},
	}
}

// Sign signe des claims avec la clé active (RS256, kid correct).
func (i *Issuer) Sign(claims jwt.MapClaims) string {
	k, kid := i.ActiveKey()
	return SignJWT(jwt.SigningMethodRS256, k, kid, claims)
}

// SignJWT signe des claims avec une méthode, une clé et un kid arbitraires
// (utile pour forger des jetons). Pour « none », passer jwt.UnsafeAllowNoneSignatureType.
func SignJWT(method jwt.SigningMethod, key any, kid string, claims jwt.MapClaims) string {
	tok := jwt.NewWithClaims(method, claims)
	if kid != "" {
		tok.Header["kid"] = kid
	}
	s, err := tok.SignedString(key)
	if err != nil {
		panic(err)
	}
	return s
}
