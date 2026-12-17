# ADR-0002 — Modèle multi-tenant : schéma partagé + Row-Level Security

- **Statut** : accepté
- **Date** : 2026-12-17
- **Issue** : #18

## Contexte

Chaque organisation cliente (tenant) doit être strictement isolée. Une fuite entre tenants est le
risque n°1 d'un SaaS. Trois modèles classiques existent.

## Options envisagées

| Option | Isolation | Coût / opérations | Migrations | Risque principal |
|---|---|---|---|---|
| Base par tenant | Très forte (physique) | Élevé : N bases, N pools, N sauvegardes | N exécutions | Complexité opérationnelle |
| Schéma par tenant | Forte | Moyen : catalogues qui grossissent | N exécutions | `search_path` mal positionné |
| **Schéma partagé + RLS** | Forte si RLS forcée | Faible : une base, un pool | Une exécution | Oubli de politique sur une nouvelle table |

## Décision

**Schéma partagé, colonne `tenant_id` sur chaque table de tenant, RLS `ENABLE` + `FORCE`.**

Propagation du tenant, étape par étape :

1. La requête HTTP arrive. En M1, le tenant est donné par l'en-tête `X-Tenant` (slug). En M2, il viendra du
   sous-domaine et devra correspondre au claim `tid` du jeton OIDC.
2. Le middleware `resolveTenant` résout le slug en identifiant (table globale `tenants`), refuse un tenant
   inconnu (404) ou suspendu (403), puis place l'identifiant dans le `context.Context`.
3. Toute lecture ou écriture passe par `db.WithTenantTx` : ouverture d'une transaction, puis
   `SELECT set_config('app.tenant_id', $1, true)`. Le `true` limite la valeur à la transaction, ce qui
   équivaut à `SET LOCAL` : aucune fuite vers la requête suivante qui réutilise la connexion du pool.
4. Chaque table a la politique `tenant_isolation` : `USING` et `WITH CHECK (tenant_id = app_current_tenant())`.
   `app_current_tenant()` renvoie `NULL` si la variable est absente ou vide, et aucune ligne ne correspond.

Rôles PostgreSQL :

| Rôle | Usage | Propriétés |
|---|---|---|
| `fanalahidy_migrator` | Applique les migrations, propriétaire des tables | `LOGIN` ; `FORCE RLS` s'applique aussi à lui |
| `fanalahidy_app` | Connexions de l'application | `NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE`, non propriétaire |

Défense en profondeur supplémentaire : clés étrangères composites `(tenant_id, id)`, de sorte qu'une zone,
une affectation ou un rattachement ne peut référencer qu'un objet du même tenant, même si le code se trompe.

## Conséquences

- Le code Go peut « oublier » un filtre `tenant_id` : PostgreSQL ne renvoie rien d'un autre tenant.
- Toute nouvelle table de tenant **doit** avoir sa politique : `TestRLSCatalog` échoue sinon (vérifié par
  mutation : désactiver la RLS sur `roles` fait échouer 4 tests).
- La table `tenants` est un registre global sans RLS, accessible uniquement aux endpoints super-admin et à
  la résolution du tenant.
- Pour des besoins transverses futurs (statistiques, support), il faudra un rôle dédié explicitement
  `BYPASSRLS`, audité, jamais utilisé par l'API.
- Les tenants partagent les ressources d'une même base (voisin bruyant) : acceptable à cette échelle.
