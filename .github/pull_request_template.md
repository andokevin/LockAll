## Contexte

Closes #

## Changements

-

## Tests

- [ ] `make test` passe localement
- [ ] Nouveaux tests ajoutés (cas nominal + cas d'attaque si pertinent)

## Checklist sécurité

- [ ] Entrées validées (`httpx.DecodeJSON`, validation explicite)
- [ ] Données de tenant uniquement via `db.WithTenantTx` ; nouvelles tables avec RLS forcée
- [ ] Deny by default / fail closed
- [ ] Aucun secret dans le code, les logs ou les messages d'erreur
- [ ] Modèle de menaces mis à jour si la surface d'attaque change
