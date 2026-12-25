---
# A trial of GitHub Agentic Workflows beside implement.yml: the owner hands an issue
# to one or the other by its label. Edit this file, then compile it into
# implement-aw.lock.yml, the workflow GitHub runs, with gh-aw v1.5.4:
#   gh aw compile implement-aw --approve
name: 実装担当（gh-aw）

on:
  issues:
    types: [labeled]
    names: [implementer/gh-aw]
  roles: [admin]
  reaction: eyes
  status-comment: true # says on the issue that a run started, and how it ended
# Only the owner's label hands an issue over, never anyone else's.
if: github.event.sender.login == github.repository_owner

permissions:
  contents: read
  issues: read
  pull-requests: read
  id-token: write # exchanged for a short-lived Anthropic token

# gh-aw takes no Claude subscription token. This one spends the Console
# organization's API credits. The ids are no secrets, but Terraform makes them
# (boykush/infrastructure-as-code), so each run reads what it last wrote.
engine:
  id: claude
  auth:
    type: github-oidc
    provider: anthropic
    federation-rule-id: ${{ needs.anthropic-ids.outputs.federation-rule-id }}
    organization-id: ${{ needs.anthropic-ids.outputs.organization-id }}
    service-account-id: ${{ needs.anthropic-ids.outputs.service-account-id }}
    workspace-id: ${{ needs.anthropic-ids.outputs.workspace-id }}
model: opus
max-ai-credits: 1000 # 10 USD a run
timeout-minutes: 60

network:
  allowed: [defaults, go, github]

tools:
  edit:
  bash: ["mise run:*", "go:*", "gofmt:*", "git:*"] # a trailing " *" compiles to the bare command, refusing any argument
  github:
    toolsets: [issues, pull_requests, repos]

# The same tools as CI, so the agent runs the checks its pull request will meet.
steps:
  - uses: jdx/mise-action@409a78585f16b1cb5a75497118d8054c35839b01 # v5.6.2

jobs:
  anthropic-ids:
    name: Anthropic の ID を読む
    needs: activation # after the check on who labelled it
    runs-on: ubuntu-latest
    permissions:
      id-token: write # assume the role that reads the parameter
    outputs:
      federation-rule-id: ${{ steps.read.outputs.federation-rule-id }}
      organization-id: ${{ steps.read.outputs.organization-id }}
      service-account-id: ${{ steps.read.outputs.service-account-id }}
      workspace-id: ${{ steps.read.outputs.workspace-id }}
    steps:
      - uses: aws-actions/configure-aws-credentials@dc15517bef6b1d2dbba9c6871a971c61ecfbc08e # v6.3.2
        with:
          aws-region: ap-northeast-1
          role-to-assume: arn:aws:iam::509266991346:role/github-actions-anthropic-ids
      - id: read
        run: |
          set -euo pipefail
          ids=$(aws ssm get-parameter --name /anthropic/livw --query Parameter.Value --output text)
          # An id that is missing stops the run here, not later as a refused login.
          jq -er '
            ("federation-rule-id", "organization-id", "service-account-id", "workspace-id") as $key
            | "\($key)=\(.[$key] // error("/anthropic/livw has no \($key)"))"
          ' <<<"$ids" >>"$GITHUB_OUTPUT"
  implementing:
    name: Project を Implementing にする
    needs: activation # after the check on who labelled it
    runs-on: ubuntu-latest
    permissions:
      contents: read # checkout, for the gh version .mise.toml pins
      id-token: write # sign the App's token through KMS
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
        with:
          persist-credentials: false
      - uses: jdx/mise-action@409a78585f16b1cb5a75497118d8054c35839b01 # v5.6.2
        with:
          install_args: gh
          cache: false # a run that writes to GitHub builds from nothing a cache could carry in
      # GITHUB_TOKEN reaches no Project; this App reaches only boykush-org's.
      - id: token
        uses: boykush/workflows/.github/actions/github-app-token@7b40b64cc95e385d3702c1ed8334a8d6b8591e92 # v1.4.0
        with:
          app: boykush-projects
          owner: boykush-org
          permission-organization-projects: write
      - name: Mark the issue Implementing
        env:
          GH_TOKEN: ${{ steps.token.outputs.token }}
          ISSUE_URL: ${{ github.event.issue.html_url }}
        run: |
          # As implement.yml does, by id: this App's token finds no item by the issue's URL.
          item=$(gh project item-add 1 --owner boykush-org --url "$ISSUE_URL" --format json --jq .id)
          project=$(gh project view 1 --owner boykush-org --format json --jq .id)
          read -r field option < <(gh project field-list 1 --owner boykush-org --format json \
            --jq '.fields[] | select(.name == "Status") | [.id, (.options[] | select(.name == "Implementing") | .id)] | @tsv')
          if [ -z "${option:-}" ]; then echo "::error::the Project has no Status option Implementing"; exit 1; fi
          gh project item-edit --id "$item" --project-id "$project" --field-id "$field" --single-select-option-id "$option"

  # The App's pull request starts CI, which GITHUB_TOKEN's would leave waiting for approval.
  safe_outputs:
    pre-steps:
      - id: writer
        uses: boykush/workflows/.github/actions/github-app-token@7b40b64cc95e385d3702c1ed8334a8d6b8591e92 # v1.4.0
        with:
          app: boykush-repo-writer
          permission-contents: write
          permission-pull-requests: write

safe-outputs:
  id-token: write
  create-pull-request:
    draft: false
    github-token: ${{ steps.writer.outputs.token }}
    github-token-for-extra-empty-commit: none
    fallback-as-issue: false
    # The rules in .github/ and AGENTS.md stay the owner's; these belong to livw.
    protected-files:
      policy: blocked
      exclude: [README.md, go.mod, go.sum]
  add-comment:
    max: 1
  # Every issue here goes on the Project, so a failure stays in the run.
  report-failure-as-issue: false
---

Implement issue #${{ github.event.issue.number }} of this repository. Read the issue and its comments first, and follow `AGENTS.md`.

If the issue does not say enough to build from, ask what is missing in a comment on it and stop.

Otherwise implement it, then run these and fix what they report:

- `mise run check`
- `go run . check`
- `go run . check -C examples/en`
- `go run . check -C examples/ja`

Commit, and open one pull request against the default branch, written in the issue's language, its body ending with `Closes #${{ github.event.issue.number }}`. Say in it which checks you ran and what they reported. If the rules in `.github/` or `AGENTS.md` need a change, leave them and say so there.
