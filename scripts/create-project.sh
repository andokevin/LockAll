#!/usr/bin/env bash
# Crée le GitHub Project « Fanalahidy Roadmap » et y ajoute toutes les issues du dépôt.
# À lancer sur ta machine (l'API GraphQL des Projects n'est pas accessible depuis la session cloud) :
#   gh auth refresh -s project
#   bash scripts/create-project.sh
set -euo pipefail
OWNER="andokevin"
REPO="andokevin/LockAll"
TITLE="Fanalahidy Roadmap"

NUM=$(gh project list --owner "$OWNER" --format json --jq ".projects[] | select(.title==\"$TITLE\") | .number" | head -n1)
if [ -z "$NUM" ]; then
  NUM=$(gh project create --owner "$OWNER" --title "$TITLE" --format json --jq .number)
  echo "Projet créé : #$NUM"
else
  echo "Projet existant : #$NUM"
fi
gh project link "$NUM" --owner "$OWNER" --repo "$REPO" || true

# Colonnes Todo / In Progress / Review / Done : on ajoute l'option « Review » au champ Status.
PID=$(gh project view "$NUM" --owner "$OWNER" --format json --jq .id)
FIELD=$(gh project field-list "$NUM" --owner "$OWNER" --format json --jq '.fields[] | select(.name=="Status")')
FID=$(jq -r .id <<<"$FIELD")
if ! jq -e '.options[] | select(.name=="Review")' <<<"$FIELD" >/dev/null; then
  gh api graphql -f query='
    mutation($fid:ID!){ updateProjectV2Field(input:{fieldId:$fid, singleSelectOptions:[
      {name:"Todo",color:GRAY,description:""},
      {name:"In Progress",color:YELLOW,description:""},
      {name:"Review",color:BLUE,description:""},
      {name:"Done",color:GREEN,description:""}]}){ projectV2Field{ ... on ProjectV2SingleSelectField { name } } } }' \
    -f fid="$FID" >/dev/null \
  && echo "Option « Review » ajoutée" \
  || echo "⚠️  Ajoute l'option « Review » à la main : Projet → Settings → Status."
fi

# Ajout de toutes les issues (ordre croissant), statut Todo.
TODO=$(gh project field-list "$NUM" --owner "$OWNER" --format json --jq '.fields[] | select(.name=="Status") | .options[] | select(.name=="Todo") | .id')
for n in $(gh issue list --repo "$REPO" --state all --limit 500 --json number --jq '.[].number' | sort -n); do
  ITEM=$(gh project item-add "$NUM" --owner "$OWNER" --url "https://github.com/$REPO/issues/$n" --format json --jq .id)
  gh project item-edit --id "$ITEM" --project-id "$PID" --field-id "$FID" --single-select-option-id "$TODO" >/dev/null
  echo "issue #$n ajoutée"
done
echo "Terminé : https://github.com/users/$OWNER/projects/$NUM"
