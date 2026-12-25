---
# livw: enabled
# owner がラベルで渡した Issue を、AI が実装する。
name: 実装担当
description: owner が implementer/agent を付けたら、AI が実装して PR を出す

# The owner hands an issue to an agent by its label, which does not say what runs it:
# GitHub Agentic Workflows does, and Claude Code Action when that cannot. Edit this
# file, then compile it into implement-aw.lock.yml, the workflow GitHub runs; CI
# checks the two agree:
#   mise run aw --approve
on:
  issues:
    types: [labeled]
    names: [implementer/agent]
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
model: sonnet
max-ai-credits: 200 # 2 USD; the check on its output has its own cap, for 3 USD a run in all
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

# gh-aw ends the agent job as a success even when the cap or an API error stopped it, and
# records the run as incomplete. Fail the job then, which is what fallback waits for.
post-steps:
  - name: Fail when the agent left the issue unfinished
    if: >-
      always() && contains(steps.collect_output.outputs.output_types, 'report_incomplete') &&
      !contains(steps.collect_output.outputs.output_types, 'create_pull_request') &&
      !contains(steps.collect_output.outputs.output_types, 'add_comment')
    run: |
      echo "::error::the agent stopped before it finished the issue"
      exit 1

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
      - uses: aws-actions/configure-aws-credentials@789683517d297d8e6dae7a179e3ab5483a61a739 # v6.3.3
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

  # API 側で実装できなくても、渡された Issue を止めない。
  fallback:
    name: gh-aw が実装できなかったら、Claude Code Action が引き継ぐ
    # Takes the issue over on the Claude subscription when the API side could not implement
    # it: no login, no credits, or over the cap. It asks nothing of the check on the agent's
    # output, which runs on the same credits. A pull request that was stopped, or a question
    # asked, is no failure of the agent job, so it stays there.
    needs: [activation, anthropic-ids, agent, detection, safe_outputs]
    detection-gate: status-only
    if: >-
      always() && needs.activation.result == 'success' &&
      (needs.anthropic-ids.result == 'failure' || needs.agent.result == 'failure') &&
      needs.safe_outputs.outputs.created_pr_number == '' && needs.safe_outputs.outputs.comment_url == ''
    runs-on: ubuntu-latest
    timeout-minutes: 60
    permissions:
      contents: read # checkout
      id-token: write # the Claude Code token and the Claude GitHub App's token
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
        with:
          persist-credentials: false
      - uses: jdx/mise-action@409a78585f16b1cb5a75497118d8054c35839b01 # v5.6.2
      - id: claude-token
        uses: boykush/workflows/.github/actions/claude-code-token@7b40b64cc95e385d3702c1ed8334a8d6b8591e92 # v1.4.0
      # No prompt: the label hands over the issue itself as the request, and the
      # action cuts the only branch Claude can push to. No github_token either, so
      # the pull request is claude[bot]'s for the owner to approve.
      # livw[gh pr create]: gh-aw が止まっても、実装を owner のレビューに出す。
      - uses: anthropics/claude-code-action@bbf0250c9672175517039bce8e01e0ec1dfc7b23 # v1.0.298
        with:
          claude_code_oauth_token: ${{ steps.claude-token.outputs.token }}
          label_trigger: implementer/agent
          claude_args: >-
            --model opus
            --allowedTools "Bash(gh pr create:*),Bash(gh issue view:*),Bash(mise run:*),Bash(go:*),Bash(gofmt:*)"
            --append-system-prompt "Implement the issue. If the issue does not say enough to build from, ask what is missing in your comment and stop. Otherwise run `mise run check`, and `go run . check` in the root and with `-C examples/en` and `-C examples/ja`, fix what they report, then commit, push, and open the pull request with `gh pr create` against the default branch, its body ending with `Closes #<the issue's number>`."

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
  threat-detection:
    max-ai-credits: 100 # 1 USD; 4 when left out
  # 実装を owner のレビューに出す。
  create-pull-request:
    draft: false
    github-token: ${{ steps.writer.outputs.token }}
    github-token-for-extra-empty-commit: none
    fallback-as-issue: false
    # The rules in .github/ and AGENTS.md stay the owner's; these belong to livw.
    protected-files:
      policy: blocked
      exclude: [README.md, go.mod, go.sum]
  # 足りないことがあれば、実装せずに聞く。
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
