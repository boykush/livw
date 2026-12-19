#!/usr/bin/env bash
# Sets the Status of issues on a Project declared in the repository, as
# action.yml describes. Needs gh, jq and yq, which GitHub's runners carry.
# The GraphQL queries are single-quoted, as their $ are GraphQL's own.
# shellcheck disable=SC2016
set -euo pipefail

fail() {
  echo "::error::$*"
  exit 1
}

# The name becomes part of a path, so it is one folder and nothing more.
[[ $PROJECT =~ ^[A-Za-z0-9_][A-Za-z0-9._-]*$ ]] || fail "project \"$PROJECT\" is not a folder name under .github/livw/projects/"
[[ -n $STATUS ]] || fail "status is empty"
read -r -a numbers <<<"${ISSUES//$'\n'/ }"
((${#numbers[@]})) || fail "no issue: the event has none, so give one with the issue input"
for n in "${numbers[@]}"; do
  [[ $n =~ ^[0-9]+$ ]] || fail "issue \"$n\" is not an issue's number"
done

# The declaration in the workspace when the job checked it out, and otherwise
# the one at the commit the run is for.
file=".github/livw/projects/$PROJECT/project.yaml"
if [[ -f "${GITHUB_WORKSPACE:-.}/$file" ]]; then
  yaml=$(cat "${GITHUB_WORKSPACE:-.}/$file")
else
  yaml=$(GH_TOKEN=$REPO_TOKEN gh api "repos/$GITHUB_REPOSITORY/contents/$file?ref=$GITHUB_SHA" \
    -H "Accept: application/vnd.github.raw") || fail "cannot read $file: is the Project declared?"
fi
declared=$(yq -o=json <<<"$yaml")

owner=$(jq -r '.owner // empty' <<<"$declared")
number=$(jq -r '.number // empty' <<<"$declared")
[[ -n $owner && $number =~ ^[0-9]+$ ]] || fail "$file needs an owner and a number"
# Matched regardless of case, as livw apply finds an option by its name.
want=$(jq -r --arg s "$STATUS" '[.fields.Status.options[]?.name | select(ascii_downcase == ($s | ascii_downcase))][0] // empty' <<<"$declared")
if [[ -z $want ]]; then
  fail "status \"$STATUS\" is not declared in $file: $(jq -r '[.fields.Status.options[]?.name] | join(", ")' <<<"$declared")"
fi

found=$(GH_TOKEN=$PROJECT_TOKEN gh api graphql -f owner="$owner" -F number="$number" -f query='
  query($owner: String!, $number: Int!) {
    repositoryOwner(login: $owner) {
      ... on User { projectV2(number: $number) { ...project } }
      ... on Organization { projectV2(number: $number) { ...project } }
    }
  }
  fragment project on ProjectV2 {
    id
    field(name: "Status") { ... on ProjectV2SingleSelectField { id options { id name } } }
  }' --jq '.data.repositoryOwner.projectV2') || fail "the token cannot reach Project $owner/$number"
[[ -n $found && $found != null ]] || fail "the token cannot reach Project $owner/$number"
project_id=$(jq -r '.id' <<<"$found")
field_id=$(jq -r '.field.id // empty' <<<"$found")
[[ -n $field_id ]] || fail "Project $owner/$number has no single-select field Status"
option_id=$(jq -r --arg s "$want" '[.field.options[] | select((.name | ascii_downcase) == ($s | ascii_downcase)) | .id][0] // empty' <<<"$found")
[[ -n $option_id ]] || fail "Project $owner/$number has no Status option \"$want\" yet: run livw apply"

for n in "${numbers[@]}"; do
  issue_id=$(GH_TOKEN=$REPO_TOKEN gh api "repos/$GITHUB_REPOSITORY/issues/$n" --jq .node_id)
  # Adding an item that is on the Project already gives back the one there.
  item_id=$(GH_TOKEN=$PROJECT_TOKEN gh api graphql -f project="$project_id" -f content="$issue_id" -f query='
    mutation($project: ID!, $content: ID!) {
      addProjectV2ItemById(input: {projectId: $project, contentId: $content}) { item { id } }
    }' --jq .data.addProjectV2ItemById.item.id)
  GH_TOKEN=$PROJECT_TOKEN gh api graphql --silent -f project="$project_id" -f item="$item_id" \
    -f field="$field_id" -f option="$option_id" -f query='
    mutation($project: ID!, $item: ID!, $field: ID!, $option: String!) {
      updateProjectV2ItemFieldValue(input: {
        projectId: $project, itemId: $item, fieldId: $field, value: {singleSelectOptionId: $option}
      }) { projectV2Item { id } }
    }'
  echo "#$n: Status is $want on $owner/$number"
done
