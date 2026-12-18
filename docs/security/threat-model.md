# Modèle de menaces — v0

- **Version** : v0.2 (M0 → M2), mise à jour prévue en v1 (#57) et v2 (#131)
- **Méthode** : STRIDE sur un diagramme de flux de données (DFD)

## Actifs

| Actif | Pourquoi il compte |
|---|---|
| Données de chaque tenant (utilisateurs, zones, rôles, responsabilités) | Confidentialité entre clients ; une fuite = incident majeur |
| Droits effectifs (affectations, délégations) | Leur altération = escalade de privilèges |
| Jetons (OIDC, DPoP, jetons d'agents) | Leur vol = usurpation d'identité |
| Journal d'audit | Preuve ; sa falsification annule toute responsabilité |
| Secrets d'infrastructure (mots de passe DB, clés de signature) | Compromission totale |

## Acteurs

| Acteur | Confiance |
|---|---|
| Super-admin de la plateforme | Élevée, mais tracé |
| Admin de tenant | Élevée dans son tenant uniquement |
| Employé (vendeur, manager…) | Limitée à ses zones et rôles |
| Agent IA (M8) | Jamais plus que l'humain qui délègue |
| Attaquant externe | Aucune |
| Insider malveillant (employé d'un tenant) | Faible : cherche à dépasser ses droits |

## DFD cible

```mermaid
flowchart LR
  subgraph Internet["Internet — non fiable"]
    U[Navigateur / client]
    AG[Agent IA]
  end
  subgraph DMZ["Frontière 1 : entrée"]
    GW[Gateway Go — PEP]
    MCPGW[Passerelle MCP]
    AK[Authentik — IdP]
  end
  subgraph Core["Frontière 2 : réseau interne"]
    CP[Control plane]
    PDP[PDP Cedar]
    SVC[Services métier]
    NATS[(NATS)]
  end
  subgraph Data["Frontière 3 : données"]
    PG[(PostgreSQL — RLS)]
  end
  U -- OIDC --> AK
  U -- JWT + DPoP --> GW
  AG -- jeton délégué + DPoP --> MCPGW
  GW --> PDP
  MCPGW --> PDP
  GW --> SVC
  CP -- API / Blueprints --> AK
  CP -- événements revoke/freeze --> NATS --> GW
  CP --> PG
  PDP --> PG
```

État M2 : **control plane**, **PostgreSQL** et **Authentik** existent. Les utilisateurs s'authentifient par OIDC ;
les routes d'administration restent réservées au jeton opérateur jusqu'à l'autorisation Cedar (M3).

## Menaces STRIDE

| ID | STRIDE | Menace | Mitigation | Statut | Issue / test |
|---|---|---|---|---|---|
| T-001 | **I**nformation disclosure | Le tenant A lit les données du tenant B (filtre `tenant_id` oublié dans le code) | RLS forcée sur chaque table, rôle applicatif sans BYPASSRLS, `WithTenantTx` obligatoire | ✅ M1 | #20, #22 — `TestRLSRawSQL`, `TestIsolationAPI` |
| T-002 | **T**ampering | Le tenant A insère ou rattache des objets chez B (références croisées) | `WITH CHECK` RLS + clés étrangères composites `(tenant_id, id)` | ✅ M1 | `TestIsolationAPI` (références croisées) |
| T-003 | **E**levation of privilege | Le rôle applicatif est propriétaire ou superuser et contourne la RLS | Rôles séparés migrator / app, `NOSUPERUSER NOBYPASSRLS` | ✅ M1 | `TestRLSCatalog` |
| T-004 | **I**nformation disclosure | Le tenant positionné fuit d'une requête à la suivante via le pool | `set_config(..., true)` limité à la transaction | ✅ M1 | `TestRLSRawSQL/pas_de_fuite_via_le_pool` |
| T-005 | **S**poofing | Un client choisit son tenant via `X-Tenant` | Le jeton doit venir de l'émetteur du tenant (`iss`, `aud`) et porter son `tid` | ✅ M2 | #40 — `TestOIDCAuthentication/changement_de_tenant` |
| T-006 | **E**levation of privilege | Mass assignment : `PATCH /users/{me}` avec `roles` ou `status` | Décodage strict (champs inconnus refusés), DTO dédiés | ✅ M1 | `TestUsersAndMemberships`, `TestDecodeJSON` |
| T-007 | **I**nformation disclosure | Énumération : distinguer « existe chez un autre tenant » et « n'existe pas » | 404 identique dans les deux cas ; identifiant invalide → 404 | ✅ M1 | `TestIsolationAPI` |
| T-008 | **I**nformation disclosure | Fuite d'erreurs internes (SQL, stack trace) | `httpx.WriteError` : 500 générique, détail seulement dans les logs | ✅ M1 | `TestWriteErrorHidesInternalErrors` |
| T-009 | **D**enial of service | Corps de requête énorme, connexions lentes | `MaxBytesReader` 1 Mio, timeouts serveur (`ReadHeaderTimeout`…) | ✅ M1 | `TestDecodeJSON/trop_gros` |
| T-010 | **E**levation of privilege | Escalade via l'héritage des zones (rôle sur une zone → zones sœurs) | Héritage uniquement vers les descendants (`<@`), `inherit=false` possible | ✅ M1 | `TestRolesInheritance` |
| T-011 | **E**levation of privilege | Droit permanent oublié (pas de date de fin) | `valid_to` sur les affectations ; obligatoire en M5 (responsabilités) | ⚠️ partiel | #67, #75 |
| T-012 | **S**poofing | Vol et rejeu d'un access token | Durée courte (M4), DPoP (M6) | ⏳ | #62, #81 |
| T-013 | **R**epudiation | Un admin nie avoir modifié un droit | Journal d'audit chaîné (M10) ; en M1 : logs structurés avec `request_id` | ⏳ | #124 |
| T-014 | **T**ampering | Falsification du journal d'audit | Chaîne de hash + checkpoints signés + CLI Rust | ⏳ | #124, #127 |
| T-015 | **I**nformation disclosure | Secret committé dans le dépôt | gitleaks en CI, `.env` ignoré, `make env` génère des secrets aléatoires | ✅ M0 | #15 |
| T-016 | **T**ampering | Dépendance vulnérable ou compromise | govulncheck, Dependabot, versions épinglées | ✅ M0 | #15 |
| T-017 | **S**poofing | Le client impose son `X-Request-Id` pour polluer les logs | Identifiant toujours généré côté serveur | ✅ M1 | `TestRequestIDIgnoresClientValue` |
| T-019 | **S**poofing | Jeton forgé (alg none, confusion RS/HS, signature/payload altérés, mauvais iss/aud, expiré) | `internal/authn` : liste blanche d'algorithmes, JWKS, contrôles iss/aud/exp/nbf/iat/durée | ✅ M2 | #41 — `TestForgedTokensAreRejected` (25 cas) |
| T-020 | **E**levation of privilege | ID token réutilisé comme access token | Présence de `scope` exigée | ✅ M2 | `TestForgedTokensAreRejected` |
| T-021 | **E**levation of privilege | Un utilisateur du tenant A obtient un jeton pour l'application de B | Application liée au groupe du tenant (policy binding Authentik) | ✅ M2 | `TestAuthentikAdapter` (+ contre-épreuve) |
| T-022 | **E**levation of privilege | Un utilisateur se donne des rôles via l'API d'administration | Routes d'admin réservées à l'opérateur jusqu'à Cedar | ✅ M2 (temporaire) | `TestOIDCAuthentication/routes_d'administration` ; #52 |
| T-023 | **E**levation of privilege | Droits retirés mais encore présents dans un jeton valide | Jeton de 5 min, claim `zv` + `claims_fresh`, statut utilisateur vérifié à chaque requête ; révocation temps réel en M6 | ⚠️ partiel | `TestOIDCAuthentication` ; #87 |
| T-024 | **I**nformation disclosure | L'outbox sans RLS expose des données d'autres tenants | Identifiants uniquement, colonnes verrouillées par test | ✅ M2 | `TestSystemTablesColumns`, ADR-0003 |
| T-025 | **D**enial of service | Jetons avec `kid` inconnu → rechargements JWKS en boucle | go-oidc limite les rechargements ; rate limiting prévu en M4 | ⚠️ partiel | #63 |
| T-026 | **S**poofing | Mots de passe d'application + `client_credentials` détournés | Désactivé par défaut (`AUTHENTIK_ALLOW_APP_PASSWORDS=false`) ; activé seulement en développement | ⚠️ config | `docs/tokens.md` |
| T-027 | **E**levation of privilege | Vol du jeton API Authentik du control plane | Secret hors du dépôt ; en production : jeton dédié à droits minimaux, rotation | ⚠️ config | ADR-0003 |
| T-018 | **E**levation of privilege | Agent IA qui dépasse les droits de son humain | Intersection des droits, durée et zone limitées, validation FIDO2 | ⏳ | #104, #109 |

## Hypothèses

- PostgreSQL et l'hôte Docker ne sont pas compromis (un superuser DB contourne la RLS).
- Le jeton opérateur (`CP_DEV_ADMIN_TOKEN`) n'est **pas** un mécanisme de production ; il sera remplacé par un
  compte opérateur OIDC avec step-up (M7).
- TLS est terminé devant la Gateway en production (hors périmètre du Compose de développement).

## Hors périmètre (v0)

- Attaques physiques, compromission de l'hébergeur.
- Déni de service volumétrique (à traiter par l'infrastructure : CDN, WAF).
