# livw

A living Definition of Workflow, read from your GitHub Actions.

[Site](https://boykush.github.io/livw/) | [日本語](https://boykush.github.io/livw/ja/) | [Demo](https://boykush.github.io/livw/demo/)

livw turns `.github/workflows` into a static site. Each job is one rule: what starts it, what it tests and what it does to an issue, and what for. The site shows the rules and how they lead from one to the next.

livw reads a workflow only when its file asks for it, with a line `# livw: enabled` above `name:`. CI, releases and the other workflows that are no rules of the team stay out of the site. `# livw: disabled` says the same as no line at all.

```yaml
# livw: enabled
name: Triage
```

This is a prototype. It knows every event a workflow can start on, and draws a rule by each activity type its `types:` names, such as "Release published" for `release: types: [published]`; an event with no `types:` starts it on every type, except `pull_request` and `pull_request_target`, which GitHub starts on `opened`, `synchronize` and `reopened` alone. A `repository_dispatch` is drawn by the names its `types:` gives, which are its sender's to choose. A workflow is about issues when it starts on `issues`, `issue_comment`, or `pull_request` or `pull_request_target` as what carries an issue's work, or when it changes an issue or such a pull request: one that starts on a release or a check and leaves both alone is not. `pull_request_target` is drawn where `pull_request` is, as it is the same pull request's activity. A `push` whose `branches` name the default branch alone, and no `tags`, is read as a pull request's merge, drawn where a rule on `pull_request: closed` that tests `github.event.pull_request.merged` is: a rule that needs its ref to be the default branch, as a GitHub App's token can, starts there. The default branch is `main`, or what `default-branch` names in `livw.yaml`.

A rule may change a pull request too, with `gh pr`, the REST API under `/repos/{owner}/{repo}/pulls` or a pull request's own mutations, and it leads to the rules that start on what it does: `gh pr create` to those on `pull_request: opened`, `gh pr edit --add-label ready` to those on `pull_request: labeled` that start on `ready`. A pull request's state is its own, never an issue's: its label `ready` is drawn as "PR labeled ready", apart from an issue's `ready`, and leads to no rule on `issues`. A merge is drawn apart from a closing: `gh pr merge` leads to a rule that tests `github.event.pull_request.merged`, to one on the push of the merge, and to one on any `pull_request: closed`, while `gh pr close` leads only to the last, and `gh pr merge --auto` only to `auto_merge_enabled`. A comment on a pull request raises `issue_comment` as one on an issue does, and a rule that tests `github.event.issue.pull_request` starts on the one it asks for. `GITHUB_TOKEN` starts no workflow on a pull request's activity, except its opening, new commits and reopening: GitHub makes the `pull_request` run, and it waits until someone with write access approves it. That line is drawn as "Starts once approved". The [examples](examples/en/.github/workflows) mark an approved pull request ready to merge in [approve-pull-requests.yml](examples/en/.github/workflows/approve-pull-requests.yml) and merge it in [merge-pull-requests.yml](examples/en/.github/workflows/merge-pull-requests.yml).

A job that starts another workflow with `gh workflow run <workflow>`, named by its file or its `name:`, leads to the rules that wait for that workflow with `workflow_run`, matched by `workflows:`: the run is drawn as its end, such as "Release completed", and the rule as starting there. The workflow in between need not be enabled; livw only passes through it. A job that starts it but does nothing to an issue is no rule, so the rules that wait for it with `needs` stand for it, or, where none does, the rules its workflow starts with. The API that does the same, `POST /repos/{owner}/{repo}/actions/workflows/<file>/dispatches` through `gh api`, is followed alike where it names the workflow by its file; a numeric id says nothing of which workflow it is. A job that raises a `repository_dispatch` with `gh api repos/{owner}/{repo}/dispatches -f event_type=<name>` leads to the rules that start on `repository_dispatch` with that name in their `types:`, and to those that name no `types:`, which start on any name. Unlike an issue's events, both start a workflow even when `GITHUB_TOKEN` raises them. The [examples](examples/en/.github/workflows) start Deploy by hand in [start-deploys.yml](examples/en/.github/workflows/start-deploys.yml) and wait for it in [confirm-deploys.yml](examples/en/.github/workflows/confirm-deploys.yml).

A rule's `if:` is read as GitHub reads it, to tell where the rule can start; the names of contexts, properties and functions are read whatever their case, as GitHub reads them. A property the event does not carry is missing, as GitHub's webhooks define the event: an issue's opening carries no label and no comment, so a rule that tests `github.event.label.name` or `github.event.comment.body` does not start there. Where a rule raises the event and writes out what it is about, the next rule's condition is read with that: the label it adds, the reason it closes with (`--reason`, `completed` where `gh issue close` names none, or `state_reason` to the REST API), the person it assigns and the milestone it sets by its title. A line is drawn only where the condition can hold, so a rule on `github.event.label.name != 'x'` starts where a rule adds any label but `x`, and one on `github.event.issue.state == 'open'` never where a rule closes the issue. What only a run knows, such as a step's result, `vars`, `secrets`, a value in a variable, or `@me`, never takes a line away. `contains(join(github.event.issue.labels.*.name, ','), 'ready')`, or the same with `toJSON`, is read as looking for the label `ready`; it may hold without it, where another label has `ready` in its name. `livw check` reports an `if:` with `${{ }}` round a part of it, such as `${{ a }} && ${{ b }}`: GitHub reads that as text, which always holds.

```bash
# livw: Tells unread issues apart.
gh issue edit "$NUMBER" --add-label triage
```

livw reads what a script does from the script, so a comment says what the call is for. Where it cannot read the call, the comment names the operation too:

```js
// livw[gh issue edit --add-label triage]: Tells unread issues apart.
await markUnread(issue);
```

An agentic workflow of [gh-aw](https://github.github.com/gh-aw/) is read from the `.md` a person writes; the `.lock.yml` compiled from it is passed over. The marker goes above `name:` inside the frontmatter, and a comment above a safe output says what it is for:

```markdown
---
# livw: enabled
name: Feature requests
description: When a feature awaits a decision, an agent weighs it and may accept it
on:
  issues:
    types: [labeled]
    names: [needs-decision]
safe-outputs:
  # Accepts what plainly fits, which readies it.
  add-labels:
    allowed: [accepted]
---
```

The agent is one rule, named by `description:`, or by `name:` without one. Its safe outputs are what it does, with the values they declare, and the site tags the rule as an agent's and marks each as done only if the agent decides to; the lifecycle draws their lines as any other's. A safe output that works on an issue or a pull request, such as `add-comment`, is read as the pull request's where the workflow starts on nothing else. The jobs under `jobs:` are read as any workflow's, before the agent or after it as gh-aw runs them. Where neither a safe output nor `safe-outputs:` names a `github-token` or a `github-app`, gh-aw takes the secret `GH_AW_GITHUB_TOKEN` if there is one and `GITHUB_TOKEN` if not, so whether it starts the next workflow is drawn as unknown. The [examples](examples/en/.github/workflows) have one in [review-features.md](examples/en/.github/workflows/review-features.md).

`livw --help` describes the form, and `livw check` lists what is left unsaid. [annotate-workflow](plugins/livw/skills/annotate-workflow/SKILL.md) is the skill that has a coding agent write the comments, and [internal/catalog](internal/catalog) is the list of operations and events livw knows.

With a CODEOWNERS file, each rule's page names the owners of its workflow, and of the labels and Projects it relies on, as the file writes them; the list and the lifecycle can be narrowed to one owner. livw reads the file the way GitHub does and asks GitHub nothing. `livw check` notes a line GitHub skips and a pattern that matches no file.

## Install

[mise](https://mise.jdx.dev/) checks the release's build provenance before installing it:

```bash
mise use "github:boykush/livw@<version>"
```

A binary from [GitHub Releases](https://github.com/boykush/livw/releases), or `go install github.com/boykush/livw@<version>`, works as well.

Then, in a repository with workflows about issues:

```bash
livw serve
```

To give your coding agent the skill:

```
/plugin marketplace add boykush/livw
/plugin install livw@livw-claude-code-plugins
```

A schedule is shown as a time, such as "Weekdays at 00:00 UTC", with its cron behind it. GitHub runs a cron in UTC; to read the times in your own zone, name it in `livw.yaml`:

```yaml
timezone: Asia/Tokyo
```

## Resources

The workflows are read; the resources they rely on on GitHub are declared beside them, one file for each kind under `.github/livw/`. Each file is optional: without it, livw leaves that kind alone.

`livw apply` creates the declared resources missing on GitHub and brings the others up to date. It deletes only what a declaration says to remove: what is on GitHub and not declared is listed and left as it is, and `--dry-run` prints the changes without making them. It takes the token from `GH_TOKEN` or `GITHUB_TOKEN` and the repository from `GITHUB_REPOSITORY` or the git remote. `--only labels` or `--only projects` applies one kind, for when each needs its own token. [apply.yml](.github/workflows/apply.yml) runs it whenever a declaration changes on main.

### Labels

`.github/livw/labels.yaml` lists the labels; in a workflow, applying them needs `issues: write`:

```yaml
- name: triage
  color: fbca04 # six hex digits, quoted if it starts with #; ededed when left out
  description: Not read yet
```

`livw apply` sets each declared label's color and description to what it declares. With the file in place, `livw check` reports a label the workflows add, take off, test for or start on that it does not declare.

### Projects

Each Project has a folder `.github/livw/projects/<name>/`, and its `project.yaml` declares the options of the Project's single-select fields, such as Status. livw reads only that file, so a README or anything else can sit beside it. A Status is state the workflows derive and set; unlike a label, no rule starts on it.

```yaml
owner: boykush-org # the user or organization the Project belongs to
number: 1 # as in its URL
fields:
  Status:
    options: # in the order the Project shows them
      - name: Todo
      - name: Implementing
        color: yellow # gray, blue, green, yellow, orange, red, pink or purple
        description: This is being implemented
        from: [Todo] # where an item may move to it from; optional
      - name: Done
        from: [Implementing]
    remove: [Stale] # options to delete; optional
```

`livw apply` writes the options in the declared order. An option keeps its id, found by its name regardless of case, so the items set to it keep their value; a color or description left out keeps the one on GitHub, and a new option is gray. An option on GitHub that is not declared is kept after the declared ones, unless `remove` names it: removing an option takes its value off every item.

A workflow's `GITHUB_TOKEN` reaches no Project, so a workflow applies labels and Projects in two runs, each with its own token: `--only labels` with `GITHUB_TOKEN`, and `--only projects` with a token that reaches the Project, such as a GitHub App's installation token with Organization Projects write. A user's Project cannot be given to an App, so this needs an organization's. Without `--only`, a Project the token cannot reach is skipped with a message; with `--only projects`, it fails. This repository's [apply.yml](.github/workflows/apply.yml) does both, the second with the token of an App installed on the organization that owns its Project. From your own machine, a token with the `project` scope reads it:

```bash
GH_TOKEN=$(gh auth token) livw apply --only projects --dry-run
```

`livw check` reports a malformed Project file.

A rule sets an option with `gh project item-edit`, which names the Project by its owner and number, and the field and option by name, so livw reads them from the call itself:

```yaml
run: |
  # livw: Not started yet.
  gh project item-edit 1 --owner boykush-org --url "$ISSUE_URL" --field Status --value Todo
```

A rule that sets it with GraphQL names them in its annotation instead, the Project by its folder: `livw[graphql updateProjectV2ItemFieldValue project=livw field=Status option=Todo]`. Where that step sets `env.STATUS` for its script, the two have to agree.

The REST API names the Project by its owner and number too, in the path, so livw reads which Project a call to `/orgs/{org}/projectsV2/{project_number}/items` or `/users/{username}/projectsV2/{project_number}/items` changes. Its `PATCH` takes the field and the option by id, as `gh project item-edit` given ids does, so an annotation names them: `livw[gh api -X PATCH orgs/boykush-org/projectsV2/1/items/{item_id} -f field=Status -f value=Todo]`. Clearing a field's value, with `--clear` or `clearProjectV2ItemFieldValue`, sets no Status.

A Project, a field or an option the declarations do not name is no failure: a team declares its Projects, and the Statuses in them, a part at a time. Where any Project is declared, `livw check` reports a call whose Project, field or option is known only when the workflow runs, as livw reads the Status from them.

### Status

Where a declared Project gives `from` to any option of its Status, the site has a Status page beside the rules and the lifecycle; without that, it has none.

`from` on an option names the options an item may move to it from. It is optional, and a Project may give it to a part of its Status only, adding to it as the team comes to know how its items move: the rules come first, and the declaration follows. `livw apply` never sends it to GitHub. The Status page draws the declared transitions, laid out in two dimensions: the Statuses run left to right in the order an item reaches them and turn back at the end of a row, a transition back to an earlier Status curves round, and an option without `from` that some `from` names is where items enter. On each transition are the rules that move an item along it, as cards: a rule goes on the transitions from the Statuses the lifecycle says an issue reaches it from, or, where it says none, on every transition into the Status it sets. Several rules may move one transition, and transitions into one Status that the same rules move join into one. A transition no rule moves is dashed: a person moves it on the Project. An option in no transition is listed apart, until a transition is declared for it, and one a rule sets that the Project does not declare is drawn dashed. Under the picture, each transition lists its rules in full, with what they test.

`livw check` reports a rule that sets a Status on an issue that comes, by the lifecycle, from one its `from` does not name. A Status without `from` is not declared yet, so no rule setting it is reported.

Where an issue reaches a rule from is read from the lifecycle, never from the declared order: up the chain of rules that leads to the rule, the Status the nearest rule before it sets. A rule that sets none is passed through. Where the chain breaks, because nothing a rule does starts the next one, the issue comes from outside the Project. Only the field named Status is drawn.

`mise run site` assembles the landing page and the demo in English and Japanese under `_site/`, and `mise run check` runs every check.

## Limits

- `gh issue`, `gh pr`, `gh project` and `gh api` calls are read in bash and sh. `gh pr checkout` and `gh pr create --dry-run` change nothing on GitHub and pass unread; `gh pr list`, `view`, `status`, `checks` and `diff` are read as looking pull requests up. Of `gh project`, the item commands are read (`item-add`, `item-edit`, `item-archive`, `item-delete`), as they change where an issue stands on a Project; the Project is named by its number, which `item-edit` given node ids instead does not show. Of `gh api`, the calls about issues under `/repos/` are read, the calls under `/pulls` that open, edit, close, reopen, merge, review, comment on or update a pull request or ask for its review, and the item calls of an organization's or a user's Project (`POST …/items`, `PATCH` and `DELETE …/items/{item_id}`); a `GET` of either is read as looking issues up. The rest of a Project's API, such as its views, fields and drafts, and the rest of `/pulls`, such as its reactions, is no business of livw's and passes unread. A `POST …/reviews` without `event` only drafts a review, which raises nothing. GraphQL, JavaScript and other shells need `livw[…]`.
- A call to `/issues/{issue_number}/…` with a pull request's number, and a mutation that works on both, such as `addLabelsToLabelable` or `addComment`, cannot be told from one on an issue, and is read as an issue's. An annotation names it as `gh pr` does it where it is a pull request's. `setPullRequestStatus` and `archivePullRequest` are not read.
- The link between a pull request and its issue, such as `Closes #N`, is not followed: a script does not say which issue a pull request carries. So a pull request's merge closes no issue in the drawing, and `addCloseIssueReferences` and `removeCloseIssueReferences` are not read. A Status is an issue's, so a rule that only changes pull requests sets none, and the Status page passes through it. Reactions, stacked pull requests, and a push to a branch other than with `gh pr` are not read either.
- Scripts are read where they are written in the workflow file, and in a composite action the workflow uses from its own repository (`uses: ./…`). A script in a file of its own, or an action from elsewhere, is not followed.
- A value is known when the script or an `env:` writes it out. Nothing is run to find one.
- A cron livw has no sure words for, such as one that names a month, is shown as written. A zone that changes its clocks has no one local time for a cron, so its times stay in UTC.
- Conditions are read from `if:`. A branch inside a script is not. What an event carries is known for `issues`, `issue_comment`, `pull_request` and `pull_request_target`, save an issue's `typed`, `untyped`, `field_added`, `field_removed` and `status_changed`, which GitHub's webhook definitions do not give yet: on these, and on any other event, a property is unknown, never missing.
- A run started with `gh workflow run`, or with the API that dispatches a workflow by its file, is followed to its end, so it leads only to a `workflow_run` that waits for that, or names no `types`. A workflow named only when the script runs, by its numeric id, or in another repository, is not followed, nor is a rule on `workflow_dispatch` that another workflow starts. A `repository_dispatch` is followed only where `gh api` raises it in the workflow's own repository with an `event_type` the script writes out: one sent with `--input`, with a name known only when the script runs, or to another repository, leads to no rule.
- An event other than an issue's or a pull request's is drawn only as where a rule starts. livw reads what a script does to an issue or a pull request, so a release, a check or a discussion a workflow makes leads to no rule that starts on it. Filters other than `types:`, such as `branches:` on `pull_request` or `names:` on `image_version`, are not read.
- Of an agentic workflow, livw reads what gh-aw v1.5.4 documents. gh-aw's own triggers, `slash_command:`, `label_command:` and shorthands such as `on: issue labeled bug`, are shown as written and joined to no other rule. What `imports:` brings in, `steps:` and what is added to gh-aw's own jobs, custom safe outputs (`jobs:`, `scripts:` and `actions:` under `safe-outputs:`), `dispatch-workflow`, and the safe outputs about anything but issues, pull requests and Projects are not read; nor is the issue gh-aw opens in place of a pull request it could not, or where no safe output is declared.
- `livw check` reports an activity type an event does not have, and `types:` under an event that has none. An event livw does not know is drawn by its name, and its `types:` are not checked.
- A `push` to any other branch, of tags, or with no `branches`, is drawn as a push. livw does not ask git or GitHub which branch is the default: `default-branch` in `livw.yaml` says so where it is not `main`.

## License

[MIT](LICENSE)
