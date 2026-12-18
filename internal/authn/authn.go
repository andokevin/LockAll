// Package authn valide les access tokens OIDC émis par l'IdP pour un tenant.
// Il est partagé par le control plane, la Gateway (M3) et la passerelle MCP
// (M8). Il doit être strict par défaut et difficile à mal utiliser :
//
//   - algorithmes asymétriques en liste blanche (jamais « none » ni HS*) ;
//   - signature vérifiée avec le JWKS de l'émetteur (rotation des clés gérée) ;
//   - iss, aud, exp, nbf, iat et durée de vie maximale contrôlés ;
//   - un ID token présenté comme access token est refusé ;
//   - le tenant du jeton (claim fanalahidy.tid) doit être celui de la requête.
//
// Toute erreur produit un refus (fail closed). Le détail est journalisé, jamais
// renvoyé au client.
package authn

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"

	"github.com/andokevin/lockall/internal/idp"
)

// Sortes de principal.
const (
	KindUser     = "user"
	KindOperator = "operator"
)

// Principal est l'identité authentifiée d'une requête.
type Principal struct {
	Kind          string          `json:"kind"`
	Subject       string          `json:"sub,omitempty"`
	TenantID      uuid.UUID       `json:"tenant_id"`
	TenantSlug    string          `json:"tenant"`
	UserID        uuid.UUID       `json:"user_id,omitempty"`
	RightsVersion int64           `json:"zv,omitempty"`
	Zones         []idp.ZoneClaim `json:"zones,omitempty"`
	Truncated     bool            `json:"zones_truncated,omitempty"`
	Scopes        []string        `json:"scopes,omitempty"`
	ACR           string          `json:"acr,omitempty"`
	AuthTime      *time.Time      `json:"auth_time,omitempty"`
	ExpiresAt     *time.Time      `json:"expires_at,omitempty"`
	TokenID       string          `json:"jti,omitempty"`
}

type ctxKey int

const principalKey ctxKey = iota

// WithPrincipal attache le principal au contexte.
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, principalKey, p)
}

// From renvoie le principal de la requête.
func From(ctx context.Context) (*Principal, bool) {
	p, ok := ctx.Value(principalKey).(*Principal)
	return p, ok && p != nil
}

// ErrInvalidToken enveloppe toutes les raisons de refus.
var ErrInvalidToken = errors.New("invalid token")

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidToken, fmt.Sprintf(format, args...))
}

// Expectation décrit ce que le jeton doit contenir pour la requête en cours.
type Expectation struct {
	Issuer     string
	Audience   string
	TenantID   uuid.UUID
	TenantSlug string
}

// Verifier valide des access tokens. Il est sûr pour un usage concurrent.
type Verifier struct {
	// Algorithms autorisés (défaut : RS256, ES256). Jamais symétriques.
	Algorithms []string
	// MaxLifetime : un jeton dont exp - iat dépasse cette durée est refusé (défaut 1 h).
	MaxLifetime time.Duration
	// Leeway : tolérance d'horloge pour iat et nbf (défaut 30 s).
	Leeway time.Duration
	// Now permet de fixer l'heure en test.
	Now func() time.Time
	// MaxTokenBytes : taille maximale du jeton (défaut 8 Kio).
	MaxTokenBytes int

	mu        sync.Mutex
	providers map[string]*oidc.Provider
}

// NewVerifier crée un vérificateur avec des valeurs sûres par défaut.
func NewVerifier() *Verifier {
	return &Verifier{
		Algorithms:    []string{oidc.RS256, oidc.ES256},
		MaxLifetime:   time.Hour,
		Leeway:        30 * time.Second,
		Now:           time.Now,
		MaxTokenBytes: 8 << 10,
		providers:     map[string]*oidc.Provider{},
	}
}

// provider renvoie (et met en cache) la configuration OIDC de l'émetteur. Le
// cache ne retient que les succès : un IdP indisponible n'est pas « mémorisé ».
func (v *Verifier) provider(ctx context.Context, issuer string) (*oidc.Provider, error) {
	v.mu.Lock()
	p, ok := v.providers[issuer]
	v.mu.Unlock()
	if ok {
		return p, nil
	}
	// Contexte détaché : le provider (et son cache JWKS) survit à la requête.
	p, err := oidc.NewProvider(context.WithoutCancel(ctx), issuer)
	if err != nil {
		return nil, fmt.Errorf("oidc discovery for %s: %w", issuer, err)
	}
	v.mu.Lock()
	v.providers[issuer] = p
	v.mu.Unlock()
	return p, nil
}

type header struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
	Kid string `json:"kid"`
}

// precheck refuse sans appel réseau les jetons manifestement invalides.
func (v *Verifier) precheck(raw string) error {
	if raw == "" || len(raw) > v.MaxTokenBytes {
		return invalid("empty or oversized token")
	}
	parts := strings.Split(raw, ".")
	if len(parts) != 3 || parts[2] == "" {
		return invalid("malformed JWS")
	}
	hb, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return invalid("bad header encoding")
	}
	var h header
	if err := json.Unmarshal(hb, &h); err != nil {
		return invalid("bad header")
	}
	if !slices.Contains(v.Algorithms, h.Alg) {
		return invalid("algorithm %q not allowed", h.Alg)
	}
	return nil
}

type claims struct {
	Scope      string      `json:"scope"`
	AZP        string      `json:"azp"`
	ACR        string      `json:"acr"`
	AuthTime   int64       `json:"auth_time"`
	IssuedAt   *int64      `json:"iat"`
	NotBefore  *int64      `json:"nbf"`
	Expiry     int64       `json:"exp"`
	JTI        string      `json:"jti"`
	Fanalahidy *idp.Claims `json:"fanalahidy"`
}

// Verify valide un access token pour la requête décrite par exp.
func (v *Verifier) Verify(ctx context.Context, raw string, exp Expectation) (*Principal, error) {
	if exp.Issuer == "" || exp.Audience == "" || exp.TenantID == uuid.Nil {
		return nil, errors.New("authn: incomplete expectation") // erreur de programmation
	}
	if err := v.precheck(raw); err != nil {
		return nil, err
	}
	p, err := v.provider(ctx, exp.Issuer)
	if err != nil {
		return nil, err
	}
	tok, err := p.Verifier(&oidc.Config{
		ClientID:             exp.Audience,
		SupportedSigningAlgs: v.Algorithms,
		Now:                  v.Now,
	}).Verify(ctx, raw)
	if err != nil {
		return nil, invalid("%v", err)
	}
	var c claims
	if err := tok.Claims(&c); err != nil {
		return nil, invalid("claims: %v", err)
	}
	now := v.Now()
	switch {
	case c.Scope == "":
		// Chez Authentik, seul l'access token porte « scope » : un ID token est refusé ici.
		return nil, invalid("not an access token (no scope claim)")
	case c.AZP != "" && c.AZP != exp.Audience:
		return nil, invalid("azp %q does not match the client", c.AZP)
	case c.IssuedAt == nil:
		return nil, invalid("missing iat")
	case time.Unix(*c.IssuedAt, 0).After(now.Add(v.Leeway)):
		return nil, invalid("iat in the future")
	case c.NotBefore != nil && time.Unix(*c.NotBefore, 0).After(now.Add(v.Leeway)):
		return nil, invalid("token not yet valid (nbf)")
	case time.Unix(c.Expiry, 0).Sub(time.Unix(*c.IssuedAt, 0)) > v.MaxLifetime:
		return nil, invalid("token lifetime exceeds %s", v.MaxLifetime)
	case c.Fanalahidy == nil:
		return nil, invalid("missing fanalahidy claims")
	case c.Fanalahidy.TenantID != exp.TenantID || c.Fanalahidy.TenantSlug != exp.TenantSlug:
		return nil, invalid("token tenant does not match the request tenant")
	case c.Fanalahidy.UserID == uuid.Nil:
		return nil, invalid("missing fanalahidy.uid")
	}
	pr := &Principal{
		Kind:          KindUser,
		Subject:       tok.Subject,
		TenantID:      c.Fanalahidy.TenantID,
		TenantSlug:    c.Fanalahidy.TenantSlug,
		UserID:        c.Fanalahidy.UserID,
		RightsVersion: c.Fanalahidy.RightsVersion,
		Zones:         c.Fanalahidy.Zones,
		Truncated:     c.Fanalahidy.ZonesTruncated,
		Scopes:        strings.Fields(c.Scope),
		ACR:           c.ACR,
		TokenID:       c.JTI,
	}
	expAt := tok.Expiry
	pr.ExpiresAt = &expAt
	if c.AuthTime > 0 {
		at := time.Unix(c.AuthTime, 0)
		pr.AuthTime = &at
	}
	return pr, nil
}

// BearerToken extrait le jeton d'un en-tête Authorization « Bearer … ».
func BearerToken(authorization string) (string, bool) {
	scheme, tok, ok := strings.Cut(authorization, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || tok == "" || strings.ContainsAny(tok, " \t") {
		return "", false
	}
	return tok, true
}
