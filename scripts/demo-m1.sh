#!/usr/bin/env bash
# Démo M1 — socle multi-tenant & zones.
# Prérequis : `make up` (stack démarrée), curl, jq.
# Rejouable : chaque exécution crée des tenants au suffixe unique.
set -euo pipefail

ENV_FILE="${ENV_FILE:-deploy/compose/.env}"
API="${API:-http://127.0.0.1:${CP_PORT:-8080}}"
TOKEN="${CP_DEV_ADMIN_TOKEN:-$(grep -E '^CP_DEV_ADMIN_TOKEN=' "$ENV_FILE" | cut -d= -f2-)}"
RUN="$(date +%s | tail -c 6)"
TMP="$(mktemp)"
trap 'rm -f "$TMP"' EXIT
A="bfv-$RUN"
B="boa-$RUN"

bold() { printf '\n\033[1m%s\033[0m\n' "$*"; }
call() { # call METHOD PATH TENANT [JSON] -> affiche "HTTP <code>" sur stderr, corps sur stdout
  local method=$1 path=$2 tenant=$3 body=${4:-}
  local args=(-s -o "$TMP" -w '%{http_code}' -X "$method" "$API$path"
              -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json')
  [[ -n $tenant ]] && args+=(-H "X-Tenant: $tenant")
  [[ -n $body ]] && args+=(-d "$body")
  local code; code=$(curl "${args[@]}")
  echo "  → HTTP $code" >&2
  cat "$TMP"
}
jid() { jq -r .id; }

bold "1. Deux tenants isolés, créés avec le gabarit « banque » (Pays > Région > Agence)"
call POST /admin/tenants "" "{\"slug\":\"$A\",\"name\":\"Banque A\",\"template\":\"banque\",\"branding\":{\"primary_color\":\"#0a7f3f\"}}" | jq -c '{slug, settings}'
call POST /admin/tenants "" "{\"slug\":\"$B\",\"name\":\"Banque B\",\"template\":\"banque\"}" | jq -c '{slug}'

TYPES=$(call GET /v1/zone-types "$A")
T_PAYS=$(jq -r '.items[] | select(.key=="pays") | .id' <<<"$TYPES")
T_REGION=$(jq -r '.items[] | select(.key=="region") | .id' <<<"$TYPES")
T_AGENCE=$(jq -r '.items[] | select(.key=="agence") | .id' <<<"$TYPES")

bold "2. Arbre de zones du tenant $A (ltree)"
MG=$(call POST /v1/zones "$A" "{\"type_id\":\"$T_PAYS\",\"name\":\"Madagascar\"}" | jid)
ANALAMANGA=$(call POST /v1/zones "$A" "{\"type_id\":\"$T_REGION\",\"parent_id\":\"$MG\",\"name\":\"Analamanga\"}" | jid)
ATSINANANA=$(call POST /v1/zones "$A" "{\"type_id\":\"$T_REGION\",\"parent_id\":\"$MG\",\"name\":\"Atsinanana\"}" | jid)
TANA=$(call POST /v1/zones "$A" "{\"type_id\":\"$T_AGENCE\",\"parent_id\":\"$ANALAMANGA\",\"name\":\"Tana Centre\"}" | jid)
IVATO=$(call POST /v1/zones "$A" "{\"type_id\":\"$T_AGENCE\",\"parent_id\":\"$ANALAMANGA\",\"name\":\"Ivato\"}" | jid)
TOAMASINA=$(call POST /v1/zones "$A" "{\"type_id\":\"$T_AGENCE\",\"parent_id\":\"$ATSINANANA\",\"name\":\"Toamasina\"}" | jid)
echo "Descendants d'Analamanga :"
call GET "/v1/zones/$ANALAMANGA/descendants" "$A" | jq -r '.items[] | "  - \(.name)"'

bold "3. Hiérarchie des types respectée : une agence ne peut pas être sous une agence"
call POST /v1/zones "$A" "{\"type_id\":\"$T_AGENCE\",\"parent_id\":\"$TANA\",\"name\":\"Sous-agence\"}" | jq -c .errors

bold "4. Rôles hérités par zone"
MANAGER_ROLE=$(call POST /v1/roles "$A" '{"key":"manager","name":"Manager","permissions":["sales:read","sales:approve"]}' | jid)
RASOA=$(call POST /v1/users "$A" "{\"email\":\"rasoa@$A.mg\",\"display_name\":\"Rasoa\"}" | jid)
call POST /v1/role-assignments "$A" "{\"user_id\":\"$RASOA\",\"role_id\":\"$MANAGER_ROLE\",\"zone_id\":\"$ANALAMANGA\",\"reason\":\"Directrice régionale Analamanga\"}" | jq -c '{reason, inherit}'
for z in "Analamanga:$ANALAMANGA" "Tana Centre:$TANA" "Ivato:$IVATO" "Toamasina:$TOAMASINA"; do
  n=$(call GET "/v1/users/$RASOA/effective-roles?zone_id=${z#*:}" "$A" 2>/dev/null | jq '.items | length')
  printf '  Rasoa sur %-12s : %s rôle(s) effectif(s)\n' "${z%%:*}" "$n"
done

bold "5. Isolation : le tenant $B tente de lire la zone et l'utilisatrice de $A"
call GET "/v1/zones/$TANA" "$B" | jq -c '{status, title}'
call GET "/v1/users/$RASOA" "$B" | jq -c '{status, title}'

bold "6. Isolation au niveau SQL : sans tenant, le rôle applicatif ne voit aucune ligne"
docker compose -f deploy/compose/compose.yaml --env-file "$ENV_FILE" exec -T postgres \
  psql -U fanalahidy_app -d fanalahidy -tAc "SELECT 'zones visibles sans tenant : ' || count(*) FROM zones" 2>/dev/null \
  || echo "  (psql indisponible — étape ignorée)"

bold "Démo terminée ✔"
