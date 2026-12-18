# Jetons et Zone Claims

## Obtention

Chaque tenant a son application OIDC dans Authentik :

| Élément | Valeur |
|---|---|
| Émetteur (`iss`) | `http://authentik.localhost:9000/application/o/fanalahidy-<slug>/` |
| Client (`aud`, `azp`) | `fanalahidy-<slug>` (client **public**, PKCE obligatoire) |
| Scopes | `openid email profile fanalahidy` (+ `offline_access`) |
| Durée de vie | access token 5 min, refresh token 8 h (révocation de la famille en cas de réutilisation) |
| Algorithme | RS256 (clé auto-signée d'Authentik en développement) |

> ⚠️ L'émetteur dépend du nom d'hôte utilisé pour joindre Authentik. Tout le monde (navigateur, scripts,
> conteneurs) doit utiliser `authentik.localhost:9000` : ajoutez `127.0.0.1 authentik.localhost` à
> `/etc/hosts` si votre système ne résout pas `*.localhost` (les conteneurs utilisent un alias réseau).

## Claim `fanalahidy`

Calculé par le control plane (`idpsync.ComputeClaims`), stocké dans l'attribut utilisateur Authentik
`fanalahidy`, recopié tel quel par le scope mapping.

```json
"fanalahidy": {
  "tid": "f5b0ef72-07e3-45d9-b283-7b277a23717f",
  "tenant": "bfv",
  "uid": "1bfcedc6-be86-41b9-bc71-0fd423a0735b",
  "zv": 3,
  "zones": [
    { "z": "ba3b9759-…", "p": "z205e…​.zba3b…", "r": ["manager"], "i": true }
  ],
  "zones_truncated": false
}
```

| Champ | Sens |
|---|---|
| `tid`, `tenant` | Tenant du jeton ; doit correspondre au tenant de la requête |
| `uid` | Identifiant Fanalahidy de l'utilisateur (le `sub` est l'identifiant Authentik) |
| `zv` | Version des droits ; comparée à la version courante pour détecter un jeton périmé |
| `zones[].z` / `p` | Zone d'affectation et son chemin ltree (identifiants, jamais les noms) |
| `zones[].r` | Rôles sur cette zone |
| `zones[].i` | Héritage vers les descendants : une zone `Z` est couverte si `Z.path` commence par `p` |
| `zones_truncated` | Plus de 50 entrées : le service doit interroger le PDP (M3) |

Seules les affectations **actives** (dates valides, utilisateur `active`) sont incluses.

## Validation (`internal/authn`)

Un access token est accepté seulement si :

1. taille ≤ 8 Kio, JWS bien formé, `alg` ∈ {RS256, ES256} (jamais `none` ni HS*) ;
2. signature valide avec le JWKS de l'émetteur du tenant (rotation des clés gérée) ;
3. `iss` = émetteur du tenant, `aud` = client du tenant, `azp` cohérent ;
4. `exp` non dépassé, `nbf`/`iat` pas dans le futur (tolérance 30 s), `exp − iat` ≤ 1 h ;
5. présence de `scope` (un **ID token** présenté comme access token est refusé) ;
6. `fanalahidy.tid` / `tenant` = tenant de la requête, `uid` présent ;
7. l'utilisateur existe dans le tenant et est `active` (vérifié par le control plane à chaque requête).

Tout refus → `401` générique ; le motif est journalisé (`token rejected`, avec `request_id`).
Les 25 attaques testées sont dans `internal/authn/authn_test.go`.
