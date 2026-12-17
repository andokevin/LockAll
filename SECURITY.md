# Politique de sécurité

Fanalahidy est un projet d'IAM : la sécurité est au cœur du produit.

## Signaler une vulnérabilité

Merci de **ne pas** ouvrir d'issue publique. Utilisez
[GitHub Private Vulnerability Reporting](https://github.com/andokevin/LockAll/security/advisories/new).

Indiquez : composant concerné, étapes de reproduction, impact estimé. Réponse sous 7 jours.

## Périmètre

Projet de recherche / portfolio, non destiné à la production à ce stade. Sont dans le périmètre :
fuite de données entre tenants, contournement d'autorisation, falsification de jeton, injection,
exposition de secrets.

## Contrôles en place

- Isolation des tenants par PostgreSQL Row-Level Security forcée (testée en CI).
- Scans automatiques : golangci-lint (gosec), govulncheck, gosec SARIF, gitleaks, Dependabot.
- Modèle de menaces : [docs/security/threat-model.md](docs/security/threat-model.md).
