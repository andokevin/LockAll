#!/usr/bin/env bash
# Démo M2 — Authentik, OIDC et Zone Claims, de bout en bout.
# Prérequis : `make up` (stack complète avec Authentik), curl, jq.
# Rejouable : chaque exécution crée des tenants au suffixe unique.
#
# Pour obtenir un jeton sans navigateur, la démo utilise le grant
# client_credentials avec un mot de passe d'application Authentik
# (activé par AUTHENTIK_ALLOW_APP_PASSWORDS=true, développement uniquement).
# Un vrai utilisateur passe par le flux Authorization Code + PKCE.
set -euo pipefail

ENV_FILE="${ENV_FILE:-deploy/compose/.env}"
API="${API:-http://127.0.0.1:${CP_PORT:-8080}}"
AK="http://authentik.localhost:${AUTHENTIK_PORT:-9000}"
# L'émetteur des jetons dépend du nom d'hôte : on force authentik.localhost → 127.0.0.1.
AK_RESOLVE=(--resolve "authentik.localhost:${AUTHENTIK_PORT:-9000}:127.0.0.1")
envval() { grep -E "^$1=" "$ENV_FILE" | cut -d= -f2-; }
TOKEN="$(envval CP_DEV_ADMIN_TOKEN)"
AK_TOKEN="$(envval AUTHENTIK_BOOTSTRAP_TOKEN)"
RUN="$(date +%s | tail -c 6)"
A="bfv-$RUN"
B="boa-$RUN"
TMP="$(mktemp)"
trap 'rm -f "$TMP"' EXIT

bold() { printf '\n\033[1m%s\033[0m\n' "$*"; }
# call METHOD PATH TENANT [JSON] [AUTH] — code HTTP sur stderr, corps sur stdout
call() {
  local method=$1 path=$2 tenant=$3 body=${4:-} auth=${5:-$TOKEN}
  local args=(-s -o "$TMP" -w '%{http_code}' -X "$method" "$API$path"
              -H "Authorization: Bearer $auth" -H 'Content-Type: application/json')
  [[ -n $tenant ]] && args+=(-H "X-Tenant: $tenant")
  [[ -n $body ]] && args+=(-d "$body")
  local code; code=$(curl "${args[@]}")
  echo "  → HTTP $code" >&2
  cat "$TMP"
}
ak() { curl -s "${AK_RESOLVE[@]}" -H "Authorization: Bearer $AK_TOKEN" -H 'Content-Type: application/json' "$@"; }
jid() { jq -r .id; }
payload() { cut -d. -f2 | tr '_-' '/+' | awk '{ l=length($0)%4; if (l==2) $0=$0"=="; else if (l==3) $0=$0"="; print }' | base64 -d 2>/dev/null; }
wait_for() { # wait_for "description" commande…
  local what=$1; shift
  for _ in $(seq 1 60); do "$@" >/dev/null 2>&1 && return 0; sleep 1; done
  echo "  ✗ délai dépassé : $what" >&2; return 1
}

bold "1. Création de deux tenants : le control plane les provisionne dans Authentik (outbox)"
call POST /admin/tenants "" "{\"slug\":\"$A\",\"name\":\"Banque A\",\"template\":\"banque\",\"branding\":{\"title\":\"Banque A\",\"primary_color\":\"#0a7f3f\"}}" >/dev/null
call POST /admin/tenants "" "{\"slug\":\"$B\",\"name\":\"Banque B\",\"template\":\"banque\"}" >/dev/null
tenant_ready() { [[ $(call GET "/admin/tenants/$1" "" 2>/dev/null | jq -r .idp.status) == ready ]]; }
wait_for "provisionnement de $A" tenant_ready "$A"
wait_for "provisionnement de $B" tenant_ready "$B"
call GET "/admin/tenants/$A" "" 2>/dev/null | jq -c '.idp | {status, issuer, client_id}'

bold "2. Zones, rôle et utilisatrice dans $A"
TYPES=$(call GET /v1/zone-types "$A" 2>/dev/null)
t() { jq -r --arg k "$1" '.items[] | select(.key==$k) | .id' <<<"$TYPES"; }
MG=$(call POST /v1/zones "$A" "{\"type_id\":\"$(t pays)\",\"name\":\"Madagascar\"}" 2>/dev/null | jid)
ANALAMANGA=$(call POST /v1/zones "$A" "{\"type_id\":\"$(t region)\",\"parent_id\":\"$MG\",\"name\":\"Analamanga\"}" 2>/dev/null | jid)
TANA=$(call POST /v1/zones "$A" "{\"type_id\":\"$(t agence)\",\"parent_id\":\"$ANALAMANGA\",\"name\":\"Tana Centre\"}" 2>/dev/null | jid)
MANAGER=$(call POST /v1/roles "$A" '{"key":"manager","name":"Manager","permissions":["sales:read","sales:approve"]}' 2>/dev/null | jid)
AUDITOR=$(call POST /v1/roles "$A" '{"key":"auditor","name":"Auditeur","permissions":["sales:read"]}' 2>/dev/null | jid)
EMAIL="rasoa@$A.mg"
RASOA=$(call POST /v1/users "$A" "{\"email\":\"$EMAIL\",\"display_name\":\"Rasoa\"}" 2>/dev/null | jid)
call POST /v1/role-assignments "$A" "{\"user_id\":\"$RASOA\",\"role_id\":\"$MANAGER\",\"zone_id\":\"$ANALAMANGA\",\"reason\":\"Directrice régionale\"}" | jq -c '{reason, inherit}'

USERNAME="$A.$EMAIL"
synced() { # l'utilisatrice existe dans Authentik avec la version de droits courante
  local zv; zv=$(call GET "/v1/users/$RASOA" "$A" 2>/dev/null | jq .rights_version)
  [[ $(ak "$AK/api/v3/core/users/?username=$(jq -rn --arg u "$USERNAME" '$u|@uri')" | jq ".results[0].attributes.fanalahidy.zv") == "$zv" ]]
}
wait_for "synchronisation de Rasoa" synced
echo "  Rasoa est synchronisée dans Authentik (username $USERNAME)"

bold "3. Jeton OIDC émis par Authentik : les Zone Claims y sont"
AK_UID=$(ak "$AK/api/v3/core/users/?username=$(jq -rn --arg u "$USERNAME" '$u|@uri')" | jq '.results[0].pk')
IDENT="demo-$RUN"
ak -X POST "$AK/api/v3/core/tokens/" -d "{\"identifier\":\"$IDENT\",\"intent\":\"app_password\",\"user\":$AK_UID,\"expiring\":true}" >/dev/null
APP_PW=$(ak "$AK/api/v3/core/tokens/$IDENT/view_key/" | jq -r .key)
get_token() {
  curl -s "${AK_RESOLVE[@]}" "$AK/application/o/token/" \
    --data-urlencode grant_type=client_credentials --data-urlencode "client_id=$1" \
    --data-urlencode "username=$USERNAME" --data-urlencode "password=$APP_PW" \
    --data-urlencode "scope=openid email profile fanalahidy" | jq -r '.access_token // empty'
}
AT=$(get_token "fanalahidy-$A")
payload <<<"$AT" | jq '{iss, aud, exp, fanalahidy}'

bold "4. /v1/me avec ce jeton : identité vérifiée par le control plane"
call GET /v1/me "$A" "" "$AT" | jq -c '{kind: .principal.kind, tenant: .principal.tenant, zones: [.principal.zones[] | {p, r}], claims_fresh}'

bold "5. Attaques"
echo "• le même jeton avec X-Tenant: $B (changement de tenant)"
call GET /v1/me "$B" "" "$AT" | jq -c '{status, title}'
echo "• jeton modifié (rôle « manager » → « admin » dans le payload)"
FORGED=$(python3 - "$AT" <<'PY'
import sys, base64, json
h, p, s = sys.argv[1].split(".")
d = json.loads(base64.urlsafe_b64decode(p + "=" * (-len(p) % 4)))
d["fanalahidy"]["zones"][0]["r"] = ["admin"]
p = base64.urlsafe_b64encode(json.dumps(d).encode()).decode().rstrip("=")
print(f"{h}.{p}.{s}")
PY
)
call GET /v1/me "$A" "" "$FORGED" | jq -c '{status, title}'
echo "• Rasoa tente d'obtenir un jeton pour l'application de $B"
[[ -z $(get_token "fanalahidy-$B") ]] && echo "  → refusé par Authentik (Rasoa n'est pas membre du groupe de $B)"
echo "• Rasoa appelle une route d'administration avec son jeton"
call GET /v1/roles "$A" "" "$AT" | jq -c '{status, title}'

bold "6. Les droits changent : le jeton en cours devient « périmé » (claim zv)"
call POST /v1/role-assignments "$A" "{\"user_id\":\"$RASOA\",\"role_id\":\"$AUDITOR\",\"zone_id\":\"$TANA\",\"reason\":\"Audit de l'agence\"}" >/dev/null
call GET /v1/me "$A" "" "$AT" 2>/dev/null | jq -c '{claims_fresh}'
wait_for "resynchronisation" synced
AT2=$(get_token "fanalahidy-$A")
call GET /v1/me "$A" "" "$AT2" 2>/dev/null | jq -c '{claims_fresh, zones: [.principal.zones[] | {p, r}]}'

bold "7. Suspension : le jeton encore valide est refusé, et Authentik n'en émet plus"
call PATCH "/v1/users/$RASOA" "$A" '{"status":"suspended"}' >/dev/null
call GET /v1/me "$A" "" "$AT2" | jq -c '{status, title}'
disabled() { [[ -z $(get_token "fanalahidy-$A") ]]; }
wait_for "désactivation dans Authentik" disabled && echo "  → plus aucun jeton émis pour Rasoa"

ak -X DELETE "$AK/api/v3/core/tokens/$IDENT/" >/dev/null || true
bold "Démo terminée ✔"
