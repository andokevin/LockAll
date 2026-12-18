# ADR-0003 — IdP adapter et synchronisation par outbox

- **Statut** : accepté
- **Date** : 2026-12-18
- **Issues** : #34, #35, #36

## Contexte

Authentik est le moteur de connexion de Fanalahidy (OIDC, WebAuthn), mais le **control plane reste la
source de vérité** des tenants, utilisateurs, zones et droits. Il faut :

1. ne pas lier le code à Authentik (Keycloak ou Zitadel doivent rester possibles) ;
2. projeter chaque changement dans l'IdP de façon **fiable** : si Authentik est indisponible, rien ne doit
   être perdu, et un changement annulé ne doit jamais être publié.

## Décision

### Interface `idp.Adapter`

```go
type Adapter interface {
    ProvisionTenant(ctx, TenantSpec) (TenantInfo, error) // iss + client_id du tenant
    DeprovisionTenant(ctx, slug) error
    UpsertUser(ctx, UserSpec) error                      // y compris les Zone Claims
    DisableUser(ctx, UserSpec) error                     // + révocation des sessions
    RevokeSessions(ctx, UserSpec) error
}
```

Types neutres uniquement (`internal/idp`). Toutes les opérations sont **idempotentes** : chercher, puis créer
ou mettre à jour. `idp.Fake` sert aux tests.

| Concept Fanalahidy | Authentik | Keycloak | Zitadel |
|---|---|---|---|
| Tenant | Groupe + marque (brand) + application/provider OIDC | Realm (ou organisation) | Organisation |
| Isolation des connexions | Policy binding : groupe du tenant → application | Realm séparé | Organisation + project grant |
| Zone Claims | Scope mapping Python lisant l'attribut `fanalahidy` | Protocol mapper (attribut utilisateur) | Action / metadata |
| Utilisateur | `<slug>.<email>`, attributs, groupe | Utilisateur du realm | Utilisateur de l'organisation |

### Projection Authentik

Pour chaque tenant : groupe `fanalahidy:<slug>`, marque `<slug>.authentik.localhost` (titre, logo, couleur
validée `#rrggbb` → aucune injection CSS), provider OAuth2 **public** (PKCE, aucun secret client),
`issuer_mode: per_provider`, access token de 5 min, refresh token de 8 h révoqué en famille en cas de
réutilisation, application `fanalahidy-<slug>` **liée au groupe du tenant** : un utilisateur du tenant A ne
peut pas obtenir de jeton pour B (vérifié par contre-épreuve, voir `TestAuthentikAdapter`).

Le scope mapping global `fanalahidy` ne contient **aucune logique** : il recopie l'attribut calculé par le
control plane. La décision reste en Go, testée.

### Outbox transactionnelle

Chaque changement métier écrit, **dans la même transaction**, une ligne `idp_outbox`
(`tenant.provision`, `user.sync`, `user.expire`). Un worker :

- réserve un lot (`FOR UPDATE SKIP LOCKED`, verrou de 2 min), appelle l'IdP **hors transaction** ;
- succès → `processed_at` (et absorbe les doublons plus anciens du même objet) ;
- échec → backoff exponentiel (2 s → 5 min), erreur conservée ; après 20 tentatives : lettre morte ;
- un utilisateur dont le tenant n'est pas encore prêt est reporté sans compter d'échec ;
- une affectation avec date de fin planifie un `user.expire` à l'échéance (claims recalculés, `zv` incrémenté).

### Exception à la RLS

`idp_outbox` porte un `tenant_id` mais **n'a pas de RLS** : le worker la traite tous tenants confondus. Elle
ne contient que des identifiants et un état technique. `TestSystemTablesColumns` verrouille ses colonnes :
toute nouvelle colonne fait échouer la CI et impose de revoir cette décision.

## Conséquences

- Authentik peut être arrêté sans perte : les changements sont appliqués au retour (`TestIdPSyncWorker`).
- Délai de projection typique : ~1 s (intervalle du worker).
- Entre un changement de droits et l'expiration du jeton (≤ 5 min), un jeton porte des claims périmés :
  le claim `zv` permet de le **détecter** (`GET /v1/me` → `claims_fresh`), la révocation temps réel arrive en M6.
- Le jeton API Authentik du control plane est puissant : en production, jeton dédié à droits minimaux,
  stocké comme secret, rotation planifiée.
- Ajouter Keycloak = implémenter `idp.Adapter` dans `internal/idp/keycloak` ; rien d'autre ne change.
