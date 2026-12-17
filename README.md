# Fanalahidy

> *Fanalahidy* signifie « clé » en malgache.
> **Access follows responsibility** — IAM multi-tenant pour les humains et les agents IA.

[![CI](https://github.com/andokevin/LockAll/actions/workflows/ci.yml/badge.svg)](https://github.com/andokevin/LockAll/actions/workflows/ci.yml)
[![Security](https://github.com/andokevin/LockAll/actions/workflows/security.yml/badge.svg)](https://github.com/andokevin/LockAll/actions/workflows/security.yml)

Chaque droit a une **raison** (une responsabilité), un **responsable**, une **zone** et une **date de fin**.

## État d'avancement

| Milestone | Statut |
|---|---|
| M0 — Fondations | ✅ monorepo, Compose, Makefile, CI, ADR, modèle de menaces v0 |
| M1 — Socle multi-tenant & zones | ✅ tenants isolés par RLS, zones ltree, rôles hérités par zone, API OpenAPI |
| M2 → M10 | ⏳ voir [docs/ROADMAP.md](docs/ROADMAP.md) |

## Démarrage rapide

Prérequis : Docker (avec Compose v2), Go ≥ 1.24 (la toolchain du `go.mod` est téléchargée automatiquement), `make`, `curl`, `jq`.

```bash
make up         # génère deploy/compose/.env (secrets aléatoires) puis démarre PostgreSQL + control plane
make demo-m1    # tenants, zones, rôles hérités, isolation
make test       # tests (PostgreSQL via TEST_DATABASE_URL ou testcontainers/Docker)
make help       # toutes les commandes
```

L'API écoute sur `http://127.0.0.1:8080` (contrat : [`api/openapi.yaml`](api/openapi.yaml)).
En M1, elle est protégée par un jeton de développement (`CP_DEV_ADMIN_TOKEN` dans `deploy/compose/.env`) ;
il sera remplacé par des jetons OIDC Authentik en M2.

```bash
TOKEN=$(grep CP_DEV_ADMIN_TOKEN deploy/compose/.env | cut -d= -f2)
curl -s -H "Authorization: Bearer $TOKEN" http://127.0.0.1:8080/admin/tenants | jq
```

## Architecture (M1)

```mermaid
flowchart LR
  admin[Admin / scripts] -- "Bearer dev token\nX-Tenant: slug" --> cp[Control plane Go\nchi + pgx]
  cp -- "fanalahidy_app\nNOBYPASSRLS\nSET LOCAL app.tenant_id" --> pg[(PostgreSQL 16\nRLS + ltree)]
  mig[migrations goose] -- fanalahidy_migrator --> pg
```

- **Isolation multi-tenant** : schéma partagé + Row-Level Security forcée sur chaque table de tenant
  ([ADR-0002](docs/adr/0002-modele-multi-tenant.md)). Le tenant est positionné par transaction
  (`set_config('app.tenant_id', …, true)`), le rôle applicatif n'est ni propriétaire ni `BYPASSRLS`.
- **Zones** : arbre `ltree` par tenant, chemins dérivés d'identifiants stables, déplacement de sous-arbre transactionnel.
- **RBAC multi-entités** : un rôle est affecté sur une zone et vaut pour ses descendants (sauf `inherit: false`) ;
  chaque affectation a une raison, un responsable optionnel et une date de fin optionnelle.

## Structure du dépôt

```
api/                    contrat OpenAPI
deploy/compose/         Docker Compose de développement
docs/                   ADR, modèle de menaces, démos, roadmap
internal/               paquets Go partagés (config, db, httpx, testutil)
learning/               exercices des issues type:learning
migrations/             migrations SQL (goose, embarquées dans le binaire)
scripts/                démos et outillage
services/control-plane/ API du control plane
services/gateway/       (M3) Gateway Go — PEP
services/mcp-gateway/   (M8) passerelle MCP
apps/console/           (M9) console React
tools/audit-cli/        (M10) CLI Rust de vérification d'audit
```

## Sécurité

- Modèle de menaces : [docs/security/threat-model.md](docs/security/threat-model.md)
- Signaler une vulnérabilité : [SECURITY.md](SECURITY.md)

## Contribuer

Voir [CONTRIBUTING.md](CONTRIBUTING.md) (Conventional Commits, une branche par issue, `Closes #n`).

## Licence

[MIT](LICENSE)
