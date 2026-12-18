// Package authentik implémente idp.Adapter pour Authentik, piloté par son API
// REST (v3). Chaque tenant Fanalahidy devient dans Authentik :
//
//   - un groupe « fanalahidy:<slug> » dont les membres sont les utilisateurs du tenant ;
//   - une marque (brand) « <slug>.<suffixe> » portant le branding du tenant ;
//   - un provider OAuth2/OIDC public (PKCE) et une application « fanalahidy-<slug> » ;
//   - une liaison de politique : seuls les membres du groupe accèdent à l'application.
//
// Un scope mapping global, « fanalahidy », recopie les claims calculés par le
// control plane (attribut utilisateur « fanalahidy ») dans les jetons.
//
// Toutes les opérations sont idempotentes : on cherche l'objet, puis on le
// crée ou on le met à jour.
package authentik

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/andokevin/lockall/internal/idp"
)

// Config paramètre l'adaptateur.
type Config struct {
	// URL est l'adresse utilisée pour appeler l'API (ex. http://authentik.localhost:9000).
	URL string
	// PublicURL est l'adresse publique d'Authentik ; elle détermine l'émetteur (iss)
	// des jetons, qui dépend de l'en-tête Host. Par défaut : URL.
	PublicURL string
	// Token est un jeton API Authentik (intent « api »).
	Token string
	// BrandDomainSuffix : le domaine de la marque d'un tenant est « <slug>.<suffixe> ».
	BrandDomainSuffix string
	// AllowAppPasswords autorise le grant client_credentials avec mot de passe
	// d'application (scripts, démos, tests). À désactiver en production.
	AllowAppPasswords bool
	// AccessTokenValidity au format Authentik (ex. « minutes=5 »).
	AccessTokenValidity string
	HTTPClient          *http.Client
}

// Nom du scope OIDC qui porte les claims Fanalahidy.
const Scope = "fanalahidy"

const scopeMappingName = "Fanalahidy: zone claims"

// Expression Python exécutée par Authentik à chaque émission de jeton. Elle
// recopie les claims calculés par le control plane, sans aucune logique :
// la source de vérité reste le control plane.
const scopeMappingExpression = `data = (request.user.attributes or {}).get("fanalahidy")
if not isinstance(data, dict):
    return {}
return {"fanalahidy": data}
`

// Adapter implémente idp.Adapter pour Authentik.
type Adapter struct {
	cfg  Config
	http *http.Client

	mu       sync.Mutex
	defaults *defaults
}

type defaults struct {
	authorizationFlow string
	invalidationFlow  string
	signingKey        string
	scopeMappings     []string // openid, email, profile, offline_access, fanalahidy
}

// New crée un adaptateur.
func New(cfg Config) (*Adapter, error) {
	if cfg.URL == "" || cfg.Token == "" {
		return nil, errors.New("authentik: URL and Token are required")
	}
	cfg.URL = strings.TrimRight(cfg.URL, "/")
	if cfg.PublicURL == "" {
		cfg.PublicURL = cfg.URL
	}
	cfg.PublicURL = strings.TrimRight(cfg.PublicURL, "/")
	if cfg.BrandDomainSuffix == "" {
		cfg.BrandDomainSuffix = "authentik.localhost"
	}
	if cfg.AccessTokenValidity == "" {
		cfg.AccessTokenValidity = "minutes=5"
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	return &Adapter{cfg: cfg, http: hc}, nil
}

// AppSlug renvoie le slug de l'application Authentik d'un tenant.
func AppSlug(tenantSlug string) string { return "fanalahidy-" + tenantSlug }

// GroupName renvoie le nom du groupe Authentik d'un tenant.
func GroupName(tenantSlug string) string { return "fanalahidy:" + tenantSlug }

// Issuer renvoie l'émetteur OIDC des jetons d'un tenant.
func (a *Adapter) Issuer(tenantSlug string) string {
	return a.cfg.PublicURL + "/application/o/" + AppSlug(tenantSlug) + "/"
}

// ---------- client HTTP ----------

// APIError est une réponse non 2xx de l'API Authentik.
type APIError struct {
	Method, Path string
	Status       int
	Body         string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("authentik %s %s: HTTP %d: %s", e.Method, e.Path, e.Status, e.Body)
}

// IsNotFound indique une réponse 404.
func IsNotFound(err error) bool {
	var e *APIError
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}

func (a *Adapter) do(ctx context.Context, method, path string, body, out any) error {
	var rdr io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.cfg.URL+"/api/v3"+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+a.cfg.Token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := a.http.Do(req)
	if err != nil {
		return fmt.Errorf("authentik %s %s: %w", method, path, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode < 200 || res.StatusCode > 299 {
		msg := string(raw)
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return &APIError{Method: method, Path: path, Status: res.StatusCode, Body: msg}
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("authentik %s %s: decode: %w", method, path, err)
		}
	}
	return nil
}

type page[T any] struct {
	Results []T `json:"results"`
}

// find renvoie le premier résultat pour lequel match est vrai (les filtres de
// l'API ne sont pas tous exacts : on revérifie côté client).
func find[T any](ctx context.Context, a *Adapter, path string, q url.Values, match func(T) bool) (*T, error) {
	q.Set("page_size", "100")
	var p page[T]
	if err := a.do(ctx, http.MethodGet, path+"?"+q.Encode(), nil, &p); err != nil {
		return nil, err
	}
	for i := range p.Results {
		if match(p.Results[i]) {
			return &p.Results[i], nil
		}
	}
	return nil, nil
}

// ---------- objets par défaut d'Authentik ----------

type flow struct {
	PK   string `json:"pk"`
	Slug string `json:"slug"`
}

type certKeyPair struct {
	PK   string `json:"pk"`
	Name string `json:"name"`
}

type scopeMapping struct {
	PK         string  `json:"pk"`
	Managed    *string `json:"managed"`
	Name       string  `json:"name"`
	ScopeName  string  `json:"scope_name"`
	Expression string  `json:"expression"`
}

func (a *Adapter) loadDefaults(ctx context.Context) (*defaults, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.defaults != nil {
		return a.defaults, nil
	}
	d := &defaults{}
	for slug, dst := range map[string]*string{
		"default-provider-authorization-implicit-consent": &d.authorizationFlow,
		"default-provider-invalidation-flow":              &d.invalidationFlow,
	} {
		f, err := find(ctx, a, "/flows/instances/", url.Values{"slug": {slug}}, func(f flow) bool { return f.Slug == slug })
		if err != nil {
			return nil, err
		}
		if f == nil {
			return nil, fmt.Errorf("authentik: flow %q not found", slug)
		}
		*dst = f.PK
	}
	const certName = "authentik Self-signed Certificate"
	c, err := find(ctx, a, "/crypto/certificatekeypairs/", url.Values{"name": {certName}}, func(c certKeyPair) bool { return c.Name == certName })
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, fmt.Errorf("authentik: certificate %q not found", certName)
	}
	d.signingKey = c.PK

	var all page[scopeMapping]
	if err := a.do(ctx, http.MethodGet, "/propertymappings/provider/scope/?page_size=200", nil, &all); err != nil {
		return nil, err
	}
	wanted := []string{"openid", "email", "profile", "offline_access"}
	for _, w := range wanted {
		key := "goauthentik.io/providers/oauth2/scope-" + w
		found := false
		for _, m := range all.Results {
			if m.Managed != nil && *m.Managed == key {
				d.scopeMappings = append(d.scopeMappings, m.PK)
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("authentik: scope mapping %q not found", key)
		}
	}
	zones, err := a.ensureScopeMapping(ctx, all.Results)
	if err != nil {
		return nil, err
	}
	d.scopeMappings = append(d.scopeMappings, zones)
	a.defaults = d
	return d, nil
}

func (a *Adapter) ensureScopeMapping(ctx context.Context, existing []scopeMapping) (string, error) {
	body := map[string]any{
		"name":        scopeMappingName,
		"scope_name":  Scope,
		"description": "Claims Fanalahidy (tenant, zones, rôles) calculés par le control plane",
		"expression":  scopeMappingExpression,
	}
	for _, m := range existing {
		if m.Name == scopeMappingName {
			if m.Expression != scopeMappingExpression || m.ScopeName != Scope {
				if err := a.do(ctx, http.MethodPatch, "/propertymappings/provider/scope/"+m.PK+"/", body, nil); err != nil {
					return "", err
				}
			}
			return m.PK, nil
		}
	}
	var created scopeMapping
	if err := a.do(ctx, http.MethodPost, "/propertymappings/provider/scope/", body, &created); err != nil {
		return "", err
	}
	return created.PK, nil
}

// ---------- tenants ----------

type group struct {
	PK   string `json:"pk"`
	Name string `json:"name"`
}

type brand struct {
	UUID   string `json:"brand_uuid"`
	Domain string `json:"domain"`
}

type provider struct {
	PK       int    `json:"pk"`
	Name     string `json:"name"`
	ClientID string `json:"client_id"`
}

type application struct {
	PK   string `json:"pk"`
	Slug string `json:"slug"`
}

type binding struct {
	PK     string  `json:"pk"`
	Target string  `json:"target"`
	Group  *string `json:"group"`
}

var colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (a *Adapter) ensureGroup(ctx context.Context, slug string) (string, error) {
	name := GroupName(slug)
	g, err := find(ctx, a, "/core/groups/", url.Values{"name": {name}}, func(g group) bool { return g.Name == name })
	if err != nil {
		return "", err
	}
	if g != nil {
		return g.PK, nil
	}
	var created group
	err = a.do(ctx, http.MethodPost, "/core/groups/", map[string]any{
		"name":       name,
		"attributes": map[string]any{"fanalahidy_tenant": slug},
	}, &created)
	return created.PK, err
}

func (a *Adapter) ensureBrand(ctx context.Context, spec idp.TenantSpec) error {
	domain := spec.Slug + "." + a.cfg.BrandDomainSuffix
	title := spec.BrandTitle
	if title == "" {
		title = spec.Name
	}
	body := map[string]any{
		"domain":         domain,
		"default":        false,
		"branding_title": title,
		"attributes":     map[string]any{"fanalahidy_tenant": spec.Slug},
	}
	if spec.LogoURL != "" {
		body["branding_logo"] = spec.LogoURL
	}
	// Seule une couleur validée (#rrggbb) est injectée dans le CSS : pas d'injection possible.
	if colorRe.MatchString(spec.PrimaryColor) {
		body["branding_custom_css"] = ":root { --ak-accent: " + spec.PrimaryColor + "; --pf-global--primary-color--100: " + spec.PrimaryColor + "; }"
	}
	b, err := find(ctx, a, "/core/brands/", url.Values{"domain": {domain}}, func(b brand) bool { return b.Domain == domain })
	if err != nil {
		return err
	}
	if b != nil {
		return a.do(ctx, http.MethodPatch, "/core/brands/"+b.UUID+"/", body, nil)
	}
	return a.do(ctx, http.MethodPost, "/core/brands/", body, nil)
}

func (a *Adapter) ensureProvider(ctx context.Context, spec idp.TenantSpec, d *defaults) (int, error) {
	name := AppSlug(spec.Slug)
	redirects := make([]map[string]string, 0, len(spec.RedirectURIs))
	for _, u := range spec.RedirectURIs {
		redirects = append(redirects, map[string]string{"matching_mode": "strict", "url": u})
	}
	grants := []string{"authorization_code", "refresh_token"}
	if a.cfg.AllowAppPasswords {
		grants = append(grants, "client_credentials")
	}
	body := map[string]any{
		"name":                       name,
		"client_type":                "public", // PKCE obligatoire, aucun secret client à protéger
		"client_id":                  name,
		"authorization_flow":         d.authorizationFlow,
		"invalidation_flow":          d.invalidationFlow,
		"property_mappings":          d.scopeMappings,
		"signing_key":                d.signingKey,
		"redirect_uris":              redirects,
		"grant_types":                grants,
		"issuer_mode":                "per_provider",
		"sub_mode":                   "user_uuid",
		"access_token_validity":      a.cfg.AccessTokenValidity,
		"refresh_token_validity":     "hours=8",
		"include_claims_in_id_token": true,
		// Réutilisation d'un refresh token déjà consommé : toute la famille est révoquée.
		"refresh_token_revoke_family_on_reuse": true,
	}
	p, err := find(ctx, a, "/providers/oauth2/", url.Values{"client_id": {name}}, func(p provider) bool { return p.ClientID == name })
	if err != nil {
		return 0, err
	}
	if p != nil {
		return p.PK, a.do(ctx, http.MethodPatch, fmt.Sprintf("/providers/oauth2/%d/", p.PK), body, nil)
	}
	var created provider
	err = a.do(ctx, http.MethodPost, "/providers/oauth2/", body, &created)
	return created.PK, err
}

func (a *Adapter) ensureApplication(ctx context.Context, spec idp.TenantSpec, providerPK int, groupPK string) error {
	slug := AppSlug(spec.Slug)
	body := map[string]any{
		"name":               "Fanalahidy — " + spec.Name,
		"slug":               slug,
		"provider":           providerPK,
		"policy_engine_mode": "any",
		"meta_description":   "Tenant " + spec.Slug,
	}
	var app application
	err := a.do(ctx, http.MethodGet, "/core/applications/"+slug+"/", nil, &app)
	switch {
	case IsNotFound(err):
		if err := a.do(ctx, http.MethodPost, "/core/applications/", body, &app); err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		if err := a.do(ctx, http.MethodPatch, "/core/applications/"+slug+"/", body, &app); err != nil {
			return err
		}
	}
	// Isolation : seuls les membres du groupe du tenant peuvent obtenir un jeton
	// pour l'application de ce tenant.
	b, err := find(ctx, a, "/policies/bindings/", url.Values{"target": {app.PK}}, func(b binding) bool {
		return b.Target == app.PK && b.Group != nil && *b.Group == groupPK
	})
	if err != nil || b != nil {
		return err
	}
	return a.do(ctx, http.MethodPost, "/policies/bindings/", map[string]any{
		"target": app.PK, "group": groupPK, "order": 0, "enabled": true,
	}, nil)
}

// ProvisionTenant implémente idp.Adapter.
func (a *Adapter) ProvisionTenant(ctx context.Context, spec idp.TenantSpec) (idp.TenantInfo, error) {
	d, err := a.loadDefaults(ctx)
	if err != nil {
		return idp.TenantInfo{}, err
	}
	groupPK, err := a.ensureGroup(ctx, spec.Slug)
	if err != nil {
		return idp.TenantInfo{}, err
	}
	if err := a.ensureBrand(ctx, spec); err != nil {
		return idp.TenantInfo{}, err
	}
	providerPK, err := a.ensureProvider(ctx, spec, d)
	if err != nil {
		return idp.TenantInfo{}, err
	}
	if err := a.ensureApplication(ctx, spec, providerPK, groupPK); err != nil {
		return idp.TenantInfo{}, err
	}
	return idp.TenantInfo{Issuer: a.Issuer(spec.Slug), ClientID: AppSlug(spec.Slug)}, nil
}

// DeprovisionTenant implémente idp.Adapter. Les utilisateurs sont désactivés
// séparément (outbox) ; ici on retire l'application, le provider, la marque
// et le groupe.
func (a *Adapter) DeprovisionTenant(ctx context.Context, slug string) error {
	appSlug := AppSlug(slug)
	if err := a.do(ctx, http.MethodDelete, "/core/applications/"+appSlug+"/", nil, nil); err != nil && !IsNotFound(err) {
		return err
	}
	if p, err := find(ctx, a, "/providers/oauth2/", url.Values{"client_id": {appSlug}}, func(p provider) bool { return p.ClientID == appSlug }); err != nil {
		return err
	} else if p != nil {
		if err := a.do(ctx, http.MethodDelete, fmt.Sprintf("/providers/oauth2/%d/", p.PK), nil, nil); err != nil && !IsNotFound(err) {
			return err
		}
	}
	domain := slug + "." + a.cfg.BrandDomainSuffix
	if b, err := find(ctx, a, "/core/brands/", url.Values{"domain": {domain}}, func(b brand) bool { return b.Domain == domain }); err != nil {
		return err
	} else if b != nil {
		if err := a.do(ctx, http.MethodDelete, "/core/brands/"+b.UUID+"/", nil, nil); err != nil && !IsNotFound(err) {
			return err
		}
	}
	name := GroupName(slug)
	if g, err := find(ctx, a, "/core/groups/", url.Values{"name": {name}}, func(g group) bool { return g.Name == name }); err != nil {
		return err
	} else if g != nil {
		if err := a.do(ctx, http.MethodDelete, "/core/groups/"+g.PK+"/", nil, nil); err != nil && !IsNotFound(err) {
			return err
		}
	}
	return nil
}

// ---------- utilisateurs ----------

type user struct {
	PK         int            `json:"pk"`
	Username   string         `json:"username"`
	Attributes map[string]any `json:"attributes"`
}

func (a *Adapter) findUser(ctx context.Context, username string) (*user, error) {
	return find(ctx, a, "/core/users/", url.Values{"username": {username}}, func(u user) bool { return u.Username == username })
}

// UpsertUser implémente idp.Adapter.
func (a *Adapter) UpsertUser(ctx context.Context, spec idp.UserSpec) error {
	name := GroupName(spec.TenantSlug)
	g, err := find(ctx, a, "/core/groups/", url.Values{"name": {name}}, func(g group) bool { return g.Name == name })
	if err != nil {
		return err
	}
	if g == nil {
		return fmt.Errorf("authentik: tenant %q is not provisioned", spec.TenantSlug)
	}
	username := spec.Username()
	existing, err := a.findUser(ctx, username)
	if err != nil {
		return err
	}
	attrs := map[string]any{}
	if existing != nil && existing.Attributes != nil {
		attrs = existing.Attributes // on préserve les attributs posés par d'autres outils
	}
	attrs["fanalahidy"] = spec.Claims
	body := map[string]any{
		"username":   username,
		"name":       spec.DisplayName,
		"email":      spec.Email,
		"is_active":  spec.Active,
		"path":       "fanalahidy/" + spec.TenantSlug,
		"type":       "internal",
		"groups":     []string{g.PK},
		"attributes": attrs,
	}
	if existing == nil {
		return a.do(ctx, http.MethodPost, "/core/users/", body, nil)
	}
	return a.do(ctx, http.MethodPatch, fmt.Sprintf("/core/users/%d/", existing.PK), body, nil)
}

// DisableUser implémente idp.Adapter.
func (a *Adapter) DisableUser(ctx context.Context, spec idp.UserSpec) error {
	spec.Active = false
	if err := a.UpsertUser(ctx, spec); err != nil {
		return err
	}
	return a.RevokeSessions(ctx, spec)
}

type session struct {
	UUID string `json:"uuid"`
}

type refreshToken struct {
	PK int `json:"pk"`
}

// RevokeSessions implémente idp.Adapter : sessions web et refresh tokens.
// Les access tokens déjà émis restent valides jusqu'à leur expiration
// (5 min) ; la révocation instantanée à la Gateway arrive en M6.
func (a *Adapter) RevokeSessions(ctx context.Context, spec idp.UserSpec) error {
	u, err := a.findUser(ctx, spec.Username())
	if err != nil || u == nil {
		return err
	}
	var sessions page[session]
	if err := a.do(ctx, http.MethodGet, "/core/authenticated_sessions/?"+url.Values{"user__username": {u.Username}, "page_size": {"200"}}.Encode(), nil, &sessions); err != nil {
		return err
	}
	for _, s := range sessions.Results {
		if err := a.do(ctx, http.MethodDelete, "/core/authenticated_sessions/"+s.UUID+"/", nil, nil); err != nil && !IsNotFound(err) {
			return err
		}
	}
	var tokens page[refreshToken]
	if err := a.do(ctx, http.MethodGet, fmt.Sprintf("/oauth2/refresh_tokens/?user=%d&page_size=200", u.PK), nil, &tokens); err != nil {
		return err
	}
	for _, t := range tokens.Results {
		if err := a.do(ctx, http.MethodDelete, fmt.Sprintf("/oauth2/refresh_tokens/%d/", t.PK), nil, nil); err != nil && !IsNotFound(err) {
			return err
		}
	}
	return nil
}

var _ idp.Adapter = (*Adapter)(nil)
