// Package idp définit l'interface entre Fanalahidy et son fournisseur
// d'identité (IdP). Le control plane est la source de vérité ; l'IdP n'est
// qu'une projection, pilotée par cette interface. Authentik est la première
// implémentation (paquet idp/authentik) ; Keycloak ou Zitadel pourront suivre
// sans toucher au reste du code (voir docs/adr/0003-idp-adapter.md).
//
// Aucun type d'un IdP particulier ne doit apparaître ici.
package idp

import (
	"context"
	"errors"
	"sync"

	"github.com/google/uuid"
)

// TenantSpec décrit l'espace de connexion à créer pour un tenant.
type TenantSpec struct {
	ID           uuid.UUID
	Slug         string
	Name         string
	BrandTitle   string
	LogoURL      string
	PrimaryColor string
	// RedirectURIs : URI de redirection OIDC autorisées (correspondance stricte).
	RedirectURIs []string
}

// TenantInfo est ce que l'IdP renvoie après provisionnement.
type TenantInfo struct {
	// Issuer est l'émetteur OIDC des jetons du tenant (claim iss).
	Issuer string
	// ClientID est l'audience attendue dans les jetons (claim aud).
	ClientID string
}

// ZoneClaim est une entrée du claim de zones : un ou plusieurs rôles sur une
// zone, hérités ou non par les descendants. Les noms courts limitent la
// taille du jeton.
type ZoneClaim struct {
	ZoneID  uuid.UUID `json:"z"`
	Path    string    `json:"p"`
	Roles   []string  `json:"r"`
	Inherit bool      `json:"i"`
}

// Claims est le contenu du claim « fanalahidy » injecté dans les jetons.
type Claims struct {
	TenantID       uuid.UUID   `json:"tid"`
	TenantSlug     string      `json:"tenant"`
	UserID         uuid.UUID   `json:"uid"`
	RightsVersion  int64       `json:"zv"`
	Zones          []ZoneClaim `json:"zones"`
	ZonesTruncated bool        `json:"zones_truncated,omitempty"`
}

// UserSpec décrit un utilisateur à projeter dans l'IdP.
type UserSpec struct {
	ID          uuid.UUID
	TenantID    uuid.UUID
	TenantSlug  string
	Email       string
	DisplayName string
	Active      bool
	Claims      Claims
}

// Username renvoie l'identifiant de connexion dans l'IdP. Il est préfixé par
// le tenant : le même e-mail peut exister dans deux tenants.
func (u UserSpec) Username() string { return u.TenantSlug + "." + u.Email }

// ErrNotSupported signale une opération non disponible pour cet IdP.
var ErrNotSupported = errors.New("idp: operation not supported")

// Adapter est implémenté par chaque IdP. Toutes les opérations sont
// idempotentes : les rejouer (retry de l'outbox) ne crée pas de doublon.
type Adapter interface {
	// ProvisionTenant crée ou met à jour l'espace de connexion du tenant.
	ProvisionTenant(ctx context.Context, spec TenantSpec) (TenantInfo, error)
	// DeprovisionTenant supprime l'espace de connexion du tenant.
	DeprovisionTenant(ctx context.Context, slug string) error
	// UpsertUser crée ou met à jour un utilisateur et ses claims.
	UpsertUser(ctx context.Context, spec UserSpec) error
	// DisableUser empêche toute nouvelle connexion et révoque les sessions.
	DisableUser(ctx context.Context, spec UserSpec) error
	// RevokeSessions coupe les sessions et refresh tokens d'un utilisateur.
	RevokeSessions(ctx context.Context, spec UserSpec) error
}

// Fake est un IdP en mémoire pour les tests.
type Fake struct {
	mu      sync.Mutex
	Tenants map[string]TenantSpec
	Users   map[uuid.UUID]UserSpec
	Revoked map[uuid.UUID]int
	// FailNext, si non nul, est renvoyée (une fois) par le prochain appel.
	FailNext error
}

// NewFake crée un IdP en mémoire.
func NewFake() *Fake {
	return &Fake{Tenants: map[string]TenantSpec{}, Users: map[uuid.UUID]UserSpec{}, Revoked: map[uuid.UUID]int{}}
}

func (f *Fake) fail() error {
	err := f.FailNext
	f.FailNext = nil
	return err
}

// ProvisionTenant implémente Adapter.
func (f *Fake) ProvisionTenant(_ context.Context, spec TenantSpec) (TenantInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail(); err != nil {
		return TenantInfo{}, err
	}
	f.Tenants[spec.Slug] = spec
	return TenantInfo{Issuer: "https://idp.fake/" + spec.Slug + "/", ClientID: "fanalahidy-" + spec.Slug}, nil
}

// DeprovisionTenant implémente Adapter.
func (f *Fake) DeprovisionTenant(_ context.Context, slug string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.Tenants, slug)
	return nil
}

// UpsertUser implémente Adapter.
func (f *Fake) UpsertUser(_ context.Context, spec UserSpec) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail(); err != nil {
		return err
	}
	f.Users[spec.ID] = spec
	return nil
}

// DisableUser implémente Adapter.
func (f *Fake) DisableUser(_ context.Context, spec UserSpec) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail(); err != nil {
		return err
	}
	spec.Active = false
	f.Users[spec.ID] = spec
	f.Revoked[spec.ID]++
	return nil
}

// RevokeSessions implémente Adapter.
func (f *Fake) RevokeSessions(_ context.Context, spec UserSpec) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Revoked[spec.ID]++
	return nil
}

// User renvoie une copie de l'utilisateur projeté (pour les tests).
func (f *Fake) User(id uuid.UUID) (UserSpec, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.Users[id]
	return u, ok
}

// Tenant renvoie une copie du tenant projeté (pour les tests).
func (f *Fake) Tenant(slug string) (TenantSpec, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.Tenants[slug]
	return t, ok
}
