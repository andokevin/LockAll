# ADR-0001 — Stack technique

- **Statut** : accepté
- **Date** : 2026-12-17
- **Issue** : #3

## Contexte

Fanalahidy est un IAM multi-tenant : sécurité, performance sur le chemin critique (Gateway), simplicité
d'exploitation et outils **gratuits** uniquement. Le développeur vient de Python/FastAPI et TypeScript ;
le projet sert aussi d'apprentissage.

## Décisions

| Besoin | Choix | Alternatives écartées | Raison |
|---|---|---|---|
| Services (control plane, Gateway, passerelle MCP) | **Go** | Python/FastAPI, Rust, Node | Binaire unique, concurrence native, excellent écosystème sécurité (go-oidc, go-webauthn, cedar-go), latence prévisible. Rust réservé à la CLI d'audit. |
| Routeur HTTP | **chi** | Gin, Echo, `net/http` seul | 100 % compatible `net/http`, middlewares composables, aucune magie. |
| Accès base | **pgx** (requêtes écrites à la main) | sqlc, GORM | pgx donne le contrôle des transactions nécessaire à la RLS (`set_config` par transaction). sqlc reste possible plus tard ; un ORM masquerait les requêtes. |
| Migrations | **goose** (SQL embarqué) | golang-migrate, Atlas | Up/Down dans un seul fichier SQL, embarqué dans le binaire. |
| Base de données | **PostgreSQL 16** | MySQL, CockroachDB | RLS, `ltree`, `jsonb`, maturité. |
| Connexion (IdP) | **Authentik** | Keycloak, Zitadel, Ory | Pilotable par API et Blueprints, Python pour les property mappings, WebAuthn natif. Isolé derrière une interface `idp.Adapter` (ADR-0003). |
| Autorisation | **Cedar** (cedar-go) | OPA/Rego, Casbin, OpenFGA | Langage lisible, analysable, deny-by-default, évaluable en Go embarqué. |
| Bus d'événements | **NATS** (à confirmer, ADR-0005) | Redis Pub/Sub, Kafka | Léger, JetStream pour le rattrapage. |
| Console | **React + TypeScript** | Vue, Svelte | Écosystème, demande du marché. |
| CLI d'audit | **Rust** | Go | Vérifier le format d'audit avec une implémentation indépendante. |
| Tests d'intégration | **testcontainers-go** + `TEST_DATABASE_URL` | mocks | Vrai PostgreSQL : la RLS ne se teste pas avec un mock. |
| CI | **GitHub Actions** | — | Gratuit pour les dépôts publics. |

## Conséquences

- Deux langages principaux (Go, TypeScript) + Rust en bonus : courbe d'apprentissage assumée (issues `type:learning`).
- Sans ORM, chaque requête SQL est visible et revue : c'est voulu pour un IAM.
- Authentik est remplaçable grâce à `idp.Adapter` ; Cedar l'est moins (les politiques des tenants sont en Cedar).
