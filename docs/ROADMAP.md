# Fanalahidy — Roadmap

> « Fanalahidy » signifie « clé » en malgache. IAM multi-tenant où **l'accès suit la responsabilité**, pour les humains et les agents IA : chaque droit a une raison, un responsable, une zone et une date de fin.

## Rythme et estimation

- Rythme : **5 h/semaine**.
- Tailles : `size:S` ≈ 6 h · `size:M` ≈ 15 h · `size:L` ≈ 30 h.
- Total : **137 issues ≈ 1992 h ≈ 398 semaines** (≈ 7,5 ans à ce rythme).
- Conseil : traiter d'abord les issues `priority:high` de M0 à M4, puis le freeze (M6) et le step-up (M7). Cela forme un MVP présentable. Le reste est une extension.

## Milestones

| Milestone | Issues | Heures | Semaines à 5 h/sem |
|---|---|---|---|
| M0 — Fondations & apprentissage | 16 | 183 | ≈ 37 |
| M1 — Socle multi-tenant & zones | 13 | 189 | ≈ 38 |
| M2 — Authentik & OIDC/JWT | 13 | 165 | ≈ 33 |
| M3 — Autorisation : Cedar + Gateway Go | 13 | 156 | ≈ 31 |
| M4 — Isolation & tests d'attaque | 10 | 96 | ≈ 19 |
| M5 — Responsabilités, RACI & délégation | 13 | 228 | ≈ 46 |
| M6 — Appareils, sessions & freeze temps réel | 12 | 192 | ≈ 38 |
| M7 — WebAuthn/FIDO2, step-up, NFC/USB | 11 | 159 | ≈ 32 |
| M8 — Agents IA & passerelle MCP | 10 | 192 | ≈ 38 |
| M9 — Console d'admin React | 11 | 207 | ≈ 41 |
| M10 — Audit, break-glass, documentation & démo | 15 | 225 | ≈ 45 |

## Tableau GitHub Project

Le projet « Fanalahidy Roadmap » (colonnes Todo / In Progress / Review / Done) se crée depuis ta machine :

```bash
gh auth refresh -s project
bash scripts/create-project.sh
```

## Comment travailler

1. Prendre la première issue non bloquée du milestone courant (colonne *Todo* du projet « Fanalahidy Roadmap »).
2. Les issues `type:learning` précèdent toujours l'issue qui utilise la technologie. Leur exercice se fait dans `learning/<techno>/`.
3. Une branche par issue (`feat/<n>-<slug>`), une PR avec `Closes #<n>`, une CI verte.
4. Chaque milestone se termine par une issue « démo » et une rétrospective dans `docs/demos/`.

## M0 — Fondations & apprentissage

| # | Issue | Taille | Priorité | Bloqué par |
|---|---|---|---|---|
| [#1](https://github.com/andokevin/LockAll/issues/1) | Initialiser le monorepo et sa structure | S | high | — |
| [#2](https://github.com/andokevin/LockAll/issues/2) | Définir les conventions Git (Conventional Commits, branches, template de PR) | S | high | [#1](https://github.com/andokevin/LockAll/issues/1) |
| [#3](https://github.com/andokevin/LockAll/issues/3) | Mettre en place les ADR et rédiger l'ADR-0001 (choix de stack) | S | high | [#1](https://github.com/andokevin/LockAll/issues/1) |
| [#4](https://github.com/andokevin/LockAll/issues/4) | Apprendre les bases de Go (modules, types, erreurs, interfaces) | L | high | [#1](https://github.com/andokevin/LockAll/issues/1) |
| [#5](https://github.com/andokevin/LockAll/issues/5) | Apprendre la concurrence et les tests en Go (goroutines, context, table-driven tests) | M | high | [#4](https://github.com/andokevin/LockAll/issues/4) |
| [#6](https://github.com/andokevin/LockAll/issues/6) | Apprendre à construire une API HTTP avec chi | M | high | [#5](https://github.com/andokevin/LockAll/issues/5) |
| [#7](https://github.com/andokevin/LockAll/issues/7) | Apprendre Docker Compose (services, volumes, healthchecks, réseaux) | M | high | [#1](https://github.com/andokevin/LockAll/issues/1) |
| [#8](https://github.com/andokevin/LockAll/issues/8) | Créer le Docker Compose de développement (PostgreSQL) | S | high | [#7](https://github.com/andokevin/LockAll/issues/7) |
| [#9](https://github.com/andokevin/LockAll/issues/9) | Créer le Makefile des tâches courantes | S | high | [#8](https://github.com/andokevin/LockAll/issues/8) |
| [#10](https://github.com/andokevin/LockAll/issues/10) | Apprendre PostgreSQL côté Go : pgx, migrations, sqlc | M | high | [#6](https://github.com/andokevin/LockAll/issues/6), [#8](https://github.com/andokevin/LockAll/issues/8) |
| [#11](https://github.com/andokevin/LockAll/issues/11) | Créer le squelette du control plane (config, logs, /healthz, arrêt propre) | M | high | [#9](https://github.com/andokevin/LockAll/issues/9), [#10](https://github.com/andokevin/LockAll/issues/10) |
| [#12](https://github.com/andokevin/LockAll/issues/12) | Mettre en place la CI GitHub Actions (lint, tests, build) | M | high | [#11](https://github.com/andokevin/LockAll/issues/11) |
| [#13](https://github.com/andokevin/LockAll/issues/13) | Apprendre la modélisation des menaces STRIDE | S | high | [#3](https://github.com/andokevin/LockAll/issues/3) |
| [#14](https://github.com/andokevin/LockAll/issues/14) | Rédiger le modèle de menaces v0 | M | high | [#13](https://github.com/andokevin/LockAll/issues/13) |
| [#15](https://github.com/andokevin/LockAll/issues/15) | Ajouter les scans de sécurité en CI (gosec, govulncheck, gitleaks, Dependabot) | S | high | [#12](https://github.com/andokevin/LockAll/issues/12) |
| [#16](https://github.com/andokevin/LockAll/issues/16) | Réaliser la démo du milestone M0 | S | medium | [#14](https://github.com/andokevin/LockAll/issues/14), [#15](https://github.com/andokevin/LockAll/issues/15) |

## M1 — Socle multi-tenant & zones

| # | Issue | Taille | Priorité | Bloqué par |
|---|---|---|---|---|
| [#17](https://github.com/andokevin/LockAll/issues/17) | Apprendre PostgreSQL Row-Level Security | M | high | [#10](https://github.com/andokevin/LockAll/issues/10) |
| [#18](https://github.com/andokevin/LockAll/issues/18) | Rédiger l'ADR du modèle multi-tenant (schéma partagé + RLS) | S | high | [#17](https://github.com/andokevin/LockAll/issues/17) |
| [#19](https://github.com/andokevin/LockAll/issues/19) | Modéliser les tenants (config, branding, migrations) | M | high | [#18](https://github.com/andokevin/LockAll/issues/18), [#11](https://github.com/andokevin/LockAll/issues/11) |
| [#20](https://github.com/andokevin/LockAll/issues/20) | Activer RLS et propager le tenant (middleware + SET LOCAL) | M | high | [#19](https://github.com/andokevin/LockAll/issues/19) |
| [#21](https://github.com/andokevin/LockAll/issues/21) | Apprendre les tests d'intégration avec testcontainers-go | S | high | [#10](https://github.com/andokevin/LockAll/issues/10) |
| [#22](https://github.com/andokevin/LockAll/issues/22) | Tester l'isolation RLS entre tenants | M | high | [#20](https://github.com/andokevin/LockAll/issues/20), [#21](https://github.com/andokevin/LockAll/issues/21) |
| [#23](https://github.com/andokevin/LockAll/issues/23) | Apprendre ltree et les requêtes hiérarchiques | S | high | [#10](https://github.com/andokevin/LockAll/issues/10) |
| [#24](https://github.com/andokevin/LockAll/issues/24) | Modéliser les types de zones configurables par tenant | M | high | [#23](https://github.com/andokevin/LockAll/issues/23), [#19](https://github.com/andokevin/LockAll/issues/19) |
| [#25](https://github.com/andokevin/LockAll/issues/25) | Modéliser les zones avec ltree (CRUD, déplacement de sous-arbre) | L | high | [#24](https://github.com/andokevin/LockAll/issues/24) |
| [#26](https://github.com/andokevin/LockAll/issues/26) | Modéliser les utilisateurs et leurs rattachements aux zones | M | high | [#25](https://github.com/andokevin/LockAll/issues/25) |
| [#27](https://github.com/andokevin/LockAll/issues/27) | Modéliser les rôles et l'héritage des affectations par zone | L | high | [#26](https://github.com/andokevin/LockAll/issues/26) |
| [#28](https://github.com/andokevin/LockAll/issues/28) | Exposer l'API REST tenants/zones/rôles (OpenAPI) | M | high | [#27](https://github.com/andokevin/LockAll/issues/27) |
| [#29](https://github.com/andokevin/LockAll/issues/29) | Réaliser la démo du milestone M1 | S | medium | [#22](https://github.com/andokevin/LockAll/issues/22), [#28](https://github.com/andokevin/LockAll/issues/28) |

## M2 — Authentik & OIDC/JWT

| # | Issue | Taille | Priorité | Bloqué par |
|---|---|---|---|---|
| [#30](https://github.com/andokevin/LockAll/issues/30) | Apprendre OAuth 2.0 et OpenID Connect (Authorization Code + PKCE) | M | high | [#11](https://github.com/andokevin/LockAll/issues/11) |
| [#31](https://github.com/andokevin/LockAll/issues/31) | Apprendre Authentik (flows, stages, providers, brands) | M | high | [#30](https://github.com/andokevin/LockAll/issues/30), [#7](https://github.com/andokevin/LockAll/issues/7) |
| [#32](https://github.com/andokevin/LockAll/issues/32) | Ajouter Authentik au Docker Compose | S | high | [#31](https://github.com/andokevin/LockAll/issues/31), [#8](https://github.com/andokevin/LockAll/issues/8) |
| [#33](https://github.com/andokevin/LockAll/issues/33) | Apprendre l'API Authentik et les Blueprints | M | high | [#32](https://github.com/andokevin/LockAll/issues/32) |
| [#34](https://github.com/andokevin/LockAll/issues/34) | Définir l'interface « IdP adapter » et son ADR | S | high | [#33](https://github.com/andokevin/LockAll/issues/33) |
| [#35](https://github.com/andokevin/LockAll/issues/35) | Implémenter le provisionnement d'un tenant dans Authentik (brand, app, provider OIDC) | L | high | [#34](https://github.com/andokevin/LockAll/issues/34), [#19](https://github.com/andokevin/LockAll/issues/19) |
| [#36](https://github.com/andokevin/LockAll/issues/36) | Synchroniser les utilisateurs du control plane vers Authentik | M | high | [#35](https://github.com/andokevin/LockAll/issues/35), [#26](https://github.com/andokevin/LockAll/issues/26) |
| [#37](https://github.com/andokevin/LockAll/issues/37) | Apprendre les expressions Python et les property mappings Authentik | S | high | [#33](https://github.com/andokevin/LockAll/issues/33) |
| [#38](https://github.com/andokevin/LockAll/issues/38) | Injecter les Zone Claims dans le JWT | M | high | [#37](https://github.com/andokevin/LockAll/issues/37), [#36](https://github.com/andokevin/LockAll/issues/36), [#27](https://github.com/andokevin/LockAll/issues/27) |
| [#39](https://github.com/andokevin/LockAll/issues/39) | Apprendre JWT/JWS/JWK et la validation sûre des jetons | S | high | [#30](https://github.com/andokevin/LockAll/issues/30) |
| [#40](https://github.com/andokevin/LockAll/issues/40) | Valider les jetons OIDC en Go (go-oidc, JWKS, iss/aud/exp, tenant) | M | high | [#39](https://github.com/andokevin/LockAll/issues/39), [#38](https://github.com/andokevin/LockAll/issues/38) |
| [#41](https://github.com/andokevin/LockAll/issues/41) | Tester les attaques JWT (alg none, signature modifiée, aud/iss, expiré) | M | high | [#40](https://github.com/andokevin/LockAll/issues/40) |
| [#42](https://github.com/andokevin/LockAll/issues/42) | Réaliser la démo du milestone M2 | S | medium | [#41](https://github.com/andokevin/LockAll/issues/41) |

## M3 — Autorisation : Cedar + Gateway Go

| # | Issue | Taille | Priorité | Bloqué par |
|---|---|---|---|---|
| [#43](https://github.com/andokevin/LockAll/issues/43) | Apprendre RBAC, ABAC, ReBAC et le policy-as-code | S | high | [#27](https://github.com/andokevin/LockAll/issues/27) |
| [#44](https://github.com/andokevin/LockAll/issues/44) | Apprendre Cedar (syntaxe, schéma, entités, évaluation) | M | high | [#43](https://github.com/andokevin/LockAll/issues/43) |
| [#45](https://github.com/andokevin/LockAll/issues/45) | Concevoir le schéma Cedar de Fanalahidy | M | high | [#44](https://github.com/andokevin/LockAll/issues/44) |
| [#46](https://github.com/andokevin/LockAll/issues/46) | Construire les entités Cedar depuis PostgreSQL (zones comme parents) | M | high | [#45](https://github.com/andokevin/LockAll/issues/45), [#27](https://github.com/andokevin/LockAll/issues/27) |
| [#47](https://github.com/andokevin/LockAll/issues/47) | Stocker et versionner les politiques Cedar par tenant | M | high | [#46](https://github.com/andokevin/LockAll/issues/46) |
| [#48](https://github.com/andokevin/LockAll/issues/48) | Exposer un PDP interne `/authorize` avec cedar-go | M | high | [#47](https://github.com/andokevin/LockAll/issues/47) |
| [#49](https://github.com/andokevin/LockAll/issues/49) | Apprendre les reverse proxies et middlewares en Go | S | high | [#6](https://github.com/andokevin/LockAll/issues/6) |
| [#50](https://github.com/andokevin/LockAll/issues/50) | Créer la Gateway Go (reverse proxy + validation JWT) | L | high | [#49](https://github.com/andokevin/LockAll/issues/49), [#40](https://github.com/andokevin/LockAll/issues/40) |
| [#51](https://github.com/andokevin/LockAll/issues/51) | Créer un service métier de démo (API « ventes » par agence) | S | high | [#50](https://github.com/andokevin/LockAll/issues/50) |
| [#52](https://github.com/andokevin/LockAll/issues/52) | Brancher la Gateway sur le PDP Cedar (deny by default) | M | high | [#51](https://github.com/andokevin/LockAll/issues/51), [#48](https://github.com/andokevin/LockAll/issues/48) |
| [#53](https://github.com/andokevin/LockAll/issues/53) | Valider et tester les politiques Cedar en CI | S | high | [#47](https://github.com/andokevin/LockAll/issues/47), [#12](https://github.com/andokevin/LockAll/issues/12) |
| [#54](https://github.com/andokevin/LockAll/issues/54) | Mesurer la latence de décision et ajouter un cache | S | medium | [#52](https://github.com/andokevin/LockAll/issues/52) |
| [#55](https://github.com/andokevin/LockAll/issues/55) | Réaliser la démo du milestone M3 | S | medium | [#52](https://github.com/andokevin/LockAll/issues/52), [#53](https://github.com/andokevin/LockAll/issues/53) |

## M4 — Isolation & tests d'attaque

| # | Issue | Taille | Priorité | Bloqué par |
|---|---|---|---|---|
| [#56](https://github.com/andokevin/LockAll/issues/56) | Apprendre l'OWASP API Security Top 10 (BOLA/IDOR, BFLA) | S | high | [#55](https://github.com/andokevin/LockAll/issues/55) |
| [#57](https://github.com/andokevin/LockAll/issues/57) | Mettre à jour le modèle de menaces (v1 : tenant, zones, gateway) | S | high | [#56](https://github.com/andokevin/LockAll/issues/56), [#14](https://github.com/andokevin/LockAll/issues/14) |
| [#58](https://github.com/andokevin/LockAll/issues/58) | Créer le harnais de tests d'attaque | M | high | [#57](https://github.com/andokevin/LockAll/issues/57) |
| [#59](https://github.com/andokevin/LockAll/issues/59) | Tester le changement de tenant (claim, en-tête, sous-domaine) | M | high | [#58](https://github.com/andokevin/LockAll/issues/58) |
| [#60](https://github.com/andokevin/LockAll/issues/60) | Tester les IDOR inter-zones et l'escalade de privilèges | M | high | [#58](https://github.com/andokevin/LockAll/issues/58) |
| [#61](https://github.com/andokevin/LockAll/issues/61) | Tester les JWT forgés de bout en bout via la Gateway | S | high | [#58](https://github.com/andokevin/LockAll/issues/58), [#41](https://github.com/andokevin/LockAll/issues/41) |
| [#62](https://github.com/andokevin/LockAll/issues/62) | Tester le rejeu de jeton et documenter la limite des jetons bearer | S | high | [#58](https://github.com/andokevin/LockAll/issues/58) |
| [#63](https://github.com/andokevin/LockAll/issues/63) | Durcir en-têtes, rate limiting et messages d'erreur | M | high | [#59](https://github.com/andokevin/LockAll/issues/59), [#60](https://github.com/andokevin/LockAll/issues/60) |
| [#64](https://github.com/andokevin/LockAll/issues/64) | Exécuter la suite d'attaque dans la CI | S | high | [#59](https://github.com/andokevin/LockAll/issues/59), [#60](https://github.com/andokevin/LockAll/issues/60), [#61](https://github.com/andokevin/LockAll/issues/61), [#62](https://github.com/andokevin/LockAll/issues/62) |
| [#65](https://github.com/andokevin/LockAll/issues/65) | Réaliser la démo du milestone M4 | S | medium | [#63](https://github.com/andokevin/LockAll/issues/63), [#64](https://github.com/andokevin/LockAll/issues/64) |

## M5 — Responsabilités, RACI & délégation

| # | Issue | Taille | Priorité | Bloqué par |
|---|---|---|---|---|
| [#66](https://github.com/andokevin/LockAll/issues/66) | Apprendre l'IGA : joiner-mover-leaver, SoD, revues d'accès, RACI | S | high | [#27](https://github.com/andokevin/LockAll/issues/27) |
| [#67](https://github.com/andokevin/LockAll/issues/67) | Modéliser les responsabilités (raison, responsable, zone, date de fin) | M | high | [#66](https://github.com/andokevin/LockAll/issues/66) |
| [#68](https://github.com/andokevin/LockAll/issues/68) | Dériver les droits à partir des responsabilités | L | high | [#67](https://github.com/andokevin/LockAll/issues/67), [#46](https://github.com/andokevin/LockAll/issues/46) |
| [#69](https://github.com/andokevin/LockAll/issues/69) | Modéliser la matrice RACI par processus | M | high | [#67](https://github.com/andokevin/LockAll/issues/67) |
| [#70](https://github.com/andokevin/LockAll/issues/70) | Créer les modèles de profils (Seller, Connect, Admin, Auditeur) | M | high | [#68](https://github.com/andokevin/LockAll/issues/68) |
| [#71](https://github.com/andokevin/LockAll/issues/71) | Implémenter le workflow Joiner | M | high | [#70](https://github.com/andokevin/LockAll/issues/70), [#36](https://github.com/andokevin/LockAll/issues/36) |
| [#72](https://github.com/andokevin/LockAll/issues/72) | Implémenter les workflows Mover et Leaver | L | high | [#71](https://github.com/andokevin/LockAll/issues/71) |
| [#73](https://github.com/andokevin/LockAll/issues/73) | Implémenter la séparation des tâches (SoD) dans Cedar | M | high | [#69](https://github.com/andokevin/LockAll/issues/69), [#47](https://github.com/andokevin/LockAll/issues/47) |
| [#74](https://github.com/andokevin/LockAll/issues/74) | Apprendre les jobs planifiés en Go (ticker, advisory locks PostgreSQL) | S | high | [#10](https://github.com/andokevin/LockAll/issues/10) |
| [#75](https://github.com/andokevin/LockAll/issues/75) | Implémenter la délégation temporaire avec expiration automatique | L | high | [#74](https://github.com/andokevin/LockAll/issues/74), [#68](https://github.com/andokevin/LockAll/issues/68) |
| [#76](https://github.com/andokevin/LockAll/issues/76) | Implémenter les campagnes de revue d'accès | L | medium | [#68](https://github.com/andokevin/LockAll/issues/68), [#74](https://github.com/andokevin/LockAll/issues/74) |
| [#77](https://github.com/andokevin/LockAll/issues/77) | Tester les abus de délégation (re-délégation, dépassement, après expiration) | M | high | [#75](https://github.com/andokevin/LockAll/issues/75), [#73](https://github.com/andokevin/LockAll/issues/73) |
| [#78](https://github.com/andokevin/LockAll/issues/78) | Réaliser la démo du milestone M5 | S | medium | [#72](https://github.com/andokevin/LockAll/issues/72), [#76](https://github.com/andokevin/LockAll/issues/76), [#77](https://github.com/andokevin/LockAll/issues/77) |

## M6 — Appareils, sessions & freeze temps réel

| # | Issue | Taille | Priorité | Bloqué par |
|---|---|---|---|---|
| [#79](https://github.com/andokevin/LockAll/issues/79) | Apprendre DPoP (RFC 9449) et les jetons liés à l'expéditeur | M | high | [#62](https://github.com/andokevin/LockAll/issues/62) |
| [#80](https://github.com/andokevin/LockAll/issues/80) | Modéliser les appareils liés au compte | M | high | [#79](https://github.com/andokevin/LockAll/issues/79), [#26](https://github.com/andokevin/LockAll/issues/26) |
| [#81](https://github.com/andokevin/LockAll/issues/81) | Vérifier les preuves DPoP dans la Gateway (htm, htu, iat, jti, ath) | L | high | [#80](https://github.com/andokevin/LockAll/issues/80), [#52](https://github.com/andokevin/LockAll/issues/52) |
| [#82](https://github.com/andokevin/LockAll/issues/82) | Lier les jetons à l'appareil (`cnf.jkt`) | M | high | [#81](https://github.com/andokevin/LockAll/issues/81), [#38](https://github.com/andokevin/LockAll/issues/38) |
| [#83](https://github.com/andokevin/LockAll/issues/83) | Tester les preuves DPoP invalides (rejeu, mauvaise clé, htu/htm, iat) | M | high | [#82](https://github.com/andokevin/LockAll/issues/82), [#58](https://github.com/andokevin/LockAll/issues/58) |
| [#84](https://github.com/andokevin/LockAll/issues/84) | Apprendre NATS (pub/sub, JetStream) et le comparer à Redis Pub/Sub | M | high | [#7](https://github.com/andokevin/LockAll/issues/7) |
| [#85](https://github.com/andokevin/LockAll/issues/85) | Ajouter NATS au Compose et rédiger l'ADR du bus d'événements | S | high | [#84](https://github.com/andokevin/LockAll/issues/84), [#8](https://github.com/andokevin/LockAll/issues/8) |
| [#86](https://github.com/andokevin/LockAll/issues/86) | Modéliser les sessions et publier les événements revoke/freeze | M | high | [#85](https://github.com/andokevin/LockAll/issues/85), [#80](https://github.com/andokevin/LockAll/issues/80) |
| [#87](https://github.com/andokevin/LockAll/issues/87) | Appliquer revoke/freeze en temps réel dans la Gateway | L | high | [#86](https://github.com/andokevin/LockAll/issues/86), [#81](https://github.com/andokevin/LockAll/issues/81) |
| [#88](https://github.com/andokevin/LockAll/issues/88) | Propager la révocation vers Authentik et le workflow Leaver | M | medium | [#87](https://github.com/andokevin/LockAll/issues/87), [#35](https://github.com/andokevin/LockAll/issues/35), [#72](https://github.com/andokevin/LockAll/issues/72) |
| [#89](https://github.com/andokevin/LockAll/issues/89) | Mesurer la latence de révocation (< 1 s) et le comportement fail-closed | M | high | [#87](https://github.com/andokevin/LockAll/issues/87) |
| [#90](https://github.com/andokevin/LockAll/issues/90) | Réaliser la démo du milestone M6 | S | medium | [#83](https://github.com/andokevin/LockAll/issues/83), [#88](https://github.com/andokevin/LockAll/issues/88), [#89](https://github.com/andokevin/LockAll/issues/89) |

## M7 — WebAuthn/FIDO2, step-up, NFC/USB

| # | Issue | Taille | Priorité | Bloqué par |
|---|---|---|---|---|
| [#91](https://github.com/andokevin/LockAll/issues/91) | Apprendre WebAuthn/FIDO2 (cérémonies, attestation, passkeys) | M | high | [#31](https://github.com/andokevin/LockAll/issues/31) |
| [#92](https://github.com/andokevin/LockAll/issues/92) | Configurer l'authentificateur virtuel Chrome DevTools et les passkeys Android | S | high | [#91](https://github.com/andokevin/LockAll/issues/91) |
| [#93](https://github.com/andokevin/LockAll/issues/93) | Configurer WebAuthn dans Authentik par tenant (Blueprint) | M | high | [#92](https://github.com/andokevin/LockAll/issues/92), [#35](https://github.com/andokevin/LockAll/issues/35) |
| [#94](https://github.com/andokevin/LockAll/issues/94) | Implémenter l'enrôlement WebAuthn avec go-webauthn | L | high | [#92](https://github.com/andokevin/LockAll/issues/92), [#80](https://github.com/andokevin/LockAll/issues/80) |
| [#95](https://github.com/andokevin/LockAll/issues/95) | Implémenter la vérification d'assertion WebAuthn côté control plane | M | high | [#94](https://github.com/andokevin/LockAll/issues/94) |
| [#96](https://github.com/andokevin/LockAll/issues/96) | Apprendre acr/amr, auth_time, max_age et RFC 9470 | S | high | [#30](https://github.com/andokevin/LockAll/issues/30) |
| [#97](https://github.com/andokevin/LockAll/issues/97) | Implémenter le step-up dans la Gateway (challenge, fraîcheur d'auth) | L | high | [#96](https://github.com/andokevin/LockAll/issues/96), [#93](https://github.com/andokevin/LockAll/issues/93), [#52](https://github.com/andokevin/LockAll/issues/52) |
| [#98](https://github.com/andokevin/LockAll/issues/98) | Déclarer les actions sensibles dans Cedar (acr, âge de l'auth) | M | high | [#97](https://github.com/andokevin/LockAll/issues/97), [#47](https://github.com/andokevin/LockAll/issues/47) |
| [#99](https://github.com/andokevin/LockAll/issues/99) | Tester les contournements du step-up (acr falsifié, auth ancienne, downgrade) | M | high | [#98](https://github.com/andokevin/LockAll/issues/98), [#58](https://github.com/andokevin/LockAll/issues/58) |
| [#100](https://github.com/andokevin/LockAll/issues/100) | Tester avec des YubiKey NFC/USB (optionnel) | S | low | [#95](https://github.com/andokevin/LockAll/issues/95), [#93](https://github.com/andokevin/LockAll/issues/93) |
| [#101](https://github.com/andokevin/LockAll/issues/101) | Réaliser la démo du milestone M7 | S | medium | [#99](https://github.com/andokevin/LockAll/issues/99), [#95](https://github.com/andokevin/LockAll/issues/95) |

## M8 — Agents IA & passerelle MCP

| # | Issue | Taille | Priorité | Bloqué par |
|---|---|---|---|---|
| [#102](https://github.com/andokevin/LockAll/issues/102) | Apprendre l'échange de jetons et la délégation (RFC 8693, claim `act`) | S | high | [#39](https://github.com/andokevin/LockAll/issues/39) |
| [#103](https://github.com/andokevin/LockAll/issues/103) | Modéliser l'identité des agents IA (agent, propriétaire, client) | M | high | [#102](https://github.com/andokevin/LockAll/issues/102), [#26](https://github.com/andokevin/LockAll/issues/26) |
| [#104](https://github.com/andokevin/LockAll/issues/104) | Implémenter la délégation humain → agent (intersection des droits, durée, zone) | L | high | [#103](https://github.com/andokevin/LockAll/issues/103), [#68](https://github.com/andokevin/LockAll/issues/68), [#75](https://github.com/andokevin/LockAll/issues/75) |
| [#105](https://github.com/andokevin/LockAll/issues/105) | Émettre des jetons d'agent délégués (act, DPoP, courte durée) | L | high | [#104](https://github.com/andokevin/LockAll/issues/104), [#82](https://github.com/andokevin/LockAll/issues/82) |
| [#106](https://github.com/andokevin/LockAll/issues/106) | Apprendre le Model Context Protocol (architecture, transports, outils) | M | high | [#6](https://github.com/andokevin/LockAll/issues/6) |
| [#107](https://github.com/andokevin/LockAll/issues/107) | Créer un serveur MCP de démo avec des outils métier | M | high | [#106](https://github.com/andokevin/LockAll/issues/106) |
| [#108](https://github.com/andokevin/LockAll/issues/108) | Créer la passerelle MCP qui autorise chaque appel d'outil via Cedar | L | high | [#105](https://github.com/andokevin/LockAll/issues/105), [#107](https://github.com/andokevin/LockAll/issues/107), [#48](https://github.com/andokevin/LockAll/issues/48) |
| [#109](https://github.com/andokevin/LockAll/issues/109) | Exiger une validation humaine FIDO2 pour les outils sensibles | L | high | [#108](https://github.com/andokevin/LockAll/issues/108), [#95](https://github.com/andokevin/LockAll/issues/95) |
| [#110](https://github.com/andokevin/LockAll/issues/110) | Tester les attaques sur agents (escalade, injection → outil interdit, jeton volé) | M | high | [#109](https://github.com/andokevin/LockAll/issues/109), [#58](https://github.com/andokevin/LockAll/issues/58) |
| [#111](https://github.com/andokevin/LockAll/issues/111) | Réaliser la démo du milestone M8 | S | medium | [#110](https://github.com/andokevin/LockAll/issues/110) |

## M9 — Console d'admin React

| # | Issue | Taille | Priorité | Bloqué par |
|---|---|---|---|---|
| [#112](https://github.com/andokevin/LockAll/issues/112) | Apprendre React + TypeScript (Vite, hooks, TanStack Query) | M | high | — |
| [#113](https://github.com/andokevin/LockAll/issues/113) | Apprendre OIDC dans une SPA (PKCE, pattern BFF) | S | high | [#112](https://github.com/andokevin/LockAll/issues/112), [#30](https://github.com/andokevin/LockAll/issues/30) |
| [#114](https://github.com/andokevin/LockAll/issues/114) | Initialiser la console (Vite, routing, client OpenAPI généré, CI) | M | high | [#113](https://github.com/andokevin/LockAll/issues/113), [#28](https://github.com/andokevin/LockAll/issues/28), [#12](https://github.com/andokevin/LockAll/issues/12) |
| [#115](https://github.com/andokevin/LockAll/issues/115) | Implémenter la connexion admin via Authentik (BFF) | M | high | [#114](https://github.com/andokevin/LockAll/issues/114), [#97](https://github.com/andokevin/LockAll/issues/97) |
| [#116](https://github.com/andokevin/LockAll/issues/116) | Construire les écrans tenant et branding | M | high | [#115](https://github.com/andokevin/LockAll/issues/115) |
| [#117](https://github.com/andokevin/LockAll/issues/117) | Construire l'éditeur d'arbre de zones | L | high | [#116](https://github.com/andokevin/LockAll/issues/116) |
| [#118](https://github.com/andokevin/LockAll/issues/118) | Construire les écrans utilisateurs, profils et responsabilités | L | high | [#117](https://github.com/andokevin/LockAll/issues/117), [#70](https://github.com/andokevin/LockAll/issues/70) |
| [#119](https://github.com/andokevin/LockAll/issues/119) | Construire l'éditeur de politiques Cedar (validation, simulation what-if) | L | medium | [#118](https://github.com/andokevin/LockAll/issues/118), [#53](https://github.com/andokevin/LockAll/issues/53) |
| [#120](https://github.com/andokevin/LockAll/issues/120) | Construire les écrans sessions, appareils, délégations et agents (freeze en un clic) | L | high | [#118](https://github.com/andokevin/LockAll/issues/118), [#87](https://github.com/andokevin/LockAll/issues/87), [#103](https://github.com/andokevin/LockAll/issues/103) |
| [#121](https://github.com/andokevin/LockAll/issues/121) | Sécuriser la console (CSP, CSRF, XSS, step-up) et ajouter les tests e2e Playwright | M | high | [#120](https://github.com/andokevin/LockAll/issues/120), [#119](https://github.com/andokevin/LockAll/issues/119) |
| [#122](https://github.com/andokevin/LockAll/issues/122) | Réaliser la démo du milestone M9 | S | medium | [#121](https://github.com/andokevin/LockAll/issues/121) |

## M10 — Audit, break-glass, documentation & démo

| # | Issue | Taille | Priorité | Bloqué par |
|---|---|---|---|---|
| [#123](https://github.com/andokevin/LockAll/issues/123) | Apprendre les journaux infalsifiables (chaînes de hash, Merkle) | S | high | — |
| [#124](https://github.com/andokevin/LockAll/issues/124) | Implémenter le journal d'audit chaîné par hash (append-only) | L | high | [#123](https://github.com/andokevin/LockAll/issues/123), [#19](https://github.com/andokevin/LockAll/issues/19) |
| [#125](https://github.com/andokevin/LockAll/issues/125) | Brancher l'audit sur tous les événements (auth, décisions, admin, agents) | M | high | [#124](https://github.com/andokevin/LockAll/issues/124), [#52](https://github.com/andokevin/LockAll/issues/52), [#108](https://github.com/andokevin/LockAll/issues/108) |
| [#126](https://github.com/andokevin/LockAll/issues/126) | Apprendre Rust (ownership, cargo, serde, clap) | L | low | — |
| [#127](https://github.com/andokevin/LockAll/issues/127) | Créer la CLI Rust de vérification d'audit | M | low | [#126](https://github.com/andokevin/LockAll/issues/126), [#124](https://github.com/andokevin/LockAll/issues/124) |
| [#128](https://github.com/andokevin/LockAll/issues/128) | Implémenter le break-glass (2 validateurs, durée limitée, alerte) | L | high | [#125](https://github.com/andokevin/LockAll/issues/125), [#97](https://github.com/andokevin/LockAll/issues/97) |
| [#129](https://github.com/andokevin/LockAll/issues/129) | Tester la falsification d'audit et l'abus du break-glass | M | high | [#127](https://github.com/andokevin/LockAll/issues/127), [#128](https://github.com/andokevin/LockAll/issues/128) |
| [#130](https://github.com/andokevin/LockAll/issues/130) | Ajouter OpenTelemetry (traces gateway → PDP → control plane) | M | low | [#52](https://github.com/andokevin/LockAll/issues/52) |
| [#131](https://github.com/andokevin/LockAll/issues/131) | Finaliser le modèle de menaces (STRIDE v2) et le rapport de sécurité | M | high | [#129](https://github.com/andokevin/LockAll/issues/129), [#57](https://github.com/andokevin/LockAll/issues/57) |
| [#132](https://github.com/andokevin/LockAll/issues/132) | Dessiner les diagrammes d'architecture (C4, séquences) | M | high | [#131](https://github.com/andokevin/LockAll/issues/131) |
| [#133](https://github.com/andokevin/LockAll/issues/133) | Rédiger le guide d'installation | S | high | [#132](https://github.com/andokevin/LockAll/issues/132) |
| [#134](https://github.com/andokevin/LockAll/issues/134) | Rédiger le README orienté recruteur (en anglais) | M | high | [#133](https://github.com/andokevin/LockAll/issues/133) |
| [#135](https://github.com/andokevin/LockAll/issues/135) | Préparer le scénario et les données de la démo finale | S | high | [#133](https://github.com/andokevin/LockAll/issues/133) |
| [#136](https://github.com/andokevin/LockAll/issues/136) | Rédiger la fiche projet pour le CV (FR/EN) | S | medium | [#134](https://github.com/andokevin/LockAll/issues/134) |
| [#137](https://github.com/andokevin/LockAll/issues/137) | Enregistrer la vidéo de démo finale (démo du milestone M10) | S | high | [#135](https://github.com/andokevin/LockAll/issues/135), [#134](https://github.com/andokevin/LockAll/issues/134) |

---

Issues générées automatiquement. Les numéros renvoient aux issues GitHub du dépôt.
