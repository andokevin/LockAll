# Contribuer à Fanalahidy

## Flux de travail (GitHub flow)

1. Prendre une issue non bloquée (voir [docs/ROADMAP.md](docs/ROADMAP.md)).
2. Créer une branche depuis `main` : `<type>/<n>-<slug>`, par exemple `feat/25-zones-ltree`, `docs/14-threat-model`.
3. Commits au format [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/).
4. Ouvrir une PR avec le template, contenant `Closes #<n>`.
5. CI verte obligatoire (lint, tests, sécurité) avant le merge (squash merge).

## Conventional Commits

```
<type>(<scope>): <résumé à l'impératif, en minuscules>

<corps : pourquoi, pas comment>

Closes #<n>
```

Types : `feat`, `fix`, `docs`, `test`, `refactor`, `perf`, `build`, `ci`, `chore`, `security`.
Scopes usuels : `control-plane`, `gateway`, `db`, `api`, `compose`, `ci`, `adr`.

Exemples :
- `feat(control-plane): déplacer un sous-arbre de zones`
- `test(db): prouver l'isolation RLS entre tenants`
- `docs(adr): ADR-0002 modèle multi-tenant`

## Règles de code

- `make fmt lint test` doit passer avant chaque push.
- Toute donnée d'un tenant passe par `db.WithTenantTx` (jamais de requête directe sur le pool).
- Toute nouvelle table portant des données de tenant : colonne `tenant_id`, RLS `ENABLE` + `FORCE`,
  politique `tenant_isolation`. Le test `TestRLSCatalog` échoue sinon.
- Les erreurs renvoyées au client sont des `httpx.Problem` ; jamais de détail interne.
- Corps JSON décodés avec `httpx.DecodeJSON` (champs inconnus refusés).

## Protection de la branche `main` (réglage GitHub, à faire une fois)

Settings → Branches → Add rule `main` : PR obligatoire, checks requis `Lint`, `Tests (PostgreSQL 16)`, `Build`,
`OpenAPI lint`, `govulncheck`, `gitleaks (secrets)` ; interdire les force-push.
