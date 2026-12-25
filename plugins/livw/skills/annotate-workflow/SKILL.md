---
name: annotate-workflow
description: Write and review the livw comments in GitHub Actions workflows. Use when adding or changing a workflow under .github/workflows that acts on issues or pull requests, when `livw check` reports a problem, or when asked whether the comments still match the scripts.
---

# Annotate a workflow for livw

livw draws a team's rules from its workflows. It reads what a script does from the script itself. What it cannot read is what a call is for, and that is what the comments say. Change the script only when asked to.

## The form

```yaml
# livw: enabled
name: Triage                         # <- the context the file's rules share
on:
  issues:
    types: [opened]
jobs:
  # Nothing starts unread.           <- what the rule is for, in one short sentence
  triage:
    name: When an issue is opened, queue it for triage   # <- the rule
    if: ...
    steps:
      - run: |
          # livw: Tells unread issues apart.
          gh issue edit "$NUMBER" --add-label triage
```

- Mark each workflow that holds the team's rules with a line `# livw: enabled` above `name:`, on its own and at the margin. livw skips a workflow without it, so CI, releases and other workflows that are no rules stay out. `# livw: disabled` says so outright, and any other `# livw…` line there is reported. Ask before marking one when it is not clear which it is.
- An agentic workflow (gh-aw) is the `.md` under `.github/workflows`, not the `.lock.yml` compiled from it, which is left alone. Its marker goes above `name:` inside the frontmatter, and a comment right above each safe output says what the agent does it for. livw reads the safe outputs themselves, so do not name them in brackets. `description:` names the agent's rule. Compile the file again after a change.
- Put the comment right above the statement that makes the call, one for each call that changes something. More comment lines below it continue the purpose.
- Do not write the operation when livw can read it: a `gh issue`, `gh pr`, `gh project` item or `gh api` call in bash or sh.
- Also comment a `gh issue list --label …` or `gh pr list --label …` that picks the issues or pull requests a script works on. It tells livw which state they come from.

Name the operation in brackets only where livw cannot read it:

```js
// livw[gh issue edit --add-label triage]: Tells unread issues apart.
await markUnread(issue);
```

- That is the case for GraphQL, JavaScript, other shells, a script in another file, a label only known at run time, and a step that only `uses:` an action. For the last one, put the comment in the YAML above the step.
- Write `gh issue …`, `gh pr …`, `gh project item-… <number> --owner <owner>`, `gh api -X <METHOD> <path> -f key=value`, or `graphql <mutation>`. For an Octokit call, write the REST call it makes.
- A mutation that works on both issues and pull requests, such as `addLabelsToLabelable` or `addComment`, is read as the issue's. Where it acts on a pull request, write it as `gh pr` does it: `gh pr edit --add-label ready`, `gh pr comment`. A pull request's label is a state of its own, apart from an issue's.
- A call that sets a Project's field by ids says no names. Write them in: `--field Status --value Todo` for `gh project item-edit`, `-f field=Status -f value=Todo` for `gh api -X PATCH …/projectsV2/<number>/items/{item_id}`, and `project=<folder> field=Status option=Todo` for `graphql updateProjectV2ItemFieldValue`.
- Keep the options that say what changes, such as labels and assignees. Leave out issue numbers, titles and bodies.

## The purpose

Say what the call is for, not what it does: livw already draws that. "Adds the triage label" says nothing new. "Tells unread issues apart" does. If neither the code nor its history tells you what it is for, ask. Do not make one up.

Keep it to one short sentence, since the site shows it in a table cell. Write it in the language the workflow's other comments are in.

## A job is a rule

A rule is what starts it, what it tests and what it does. A job holds all three: its workflow's `on:`, its own `if:`, and its steps. So each job is one rule on the site, and the workflow is the context its rules share.

- Name the job as its rule: what happens, what it tests, then what is done, short enough to read in a list. "When an issue the owner files is a bug, queue it for triage" says all three. Two jobs that branch on the body are two rules, and each name says its own case.
- Name the workflow after the context, with a noun phrase such as "Triage". Its name is not shown as a rule.
- A job that `needs` another starts when that one is done. livw draws the line from one rule to the next.
- A job that does nothing to an issue or a pull request is no rule and is not drawn. One that needs it still carries its condition.

## Check

1. Run `livw check`. It reads only the enabled workflows, and says so when none is. It lists the operations with no purpose, the calls livw could not read, and the comments that fit no call.
2. Read what it cannot judge: whether each `livw[…]` still matches the code below it, and whether each purpose is still true.
3. Look at the broken links in `livw serve`. GITHUB_TOKEN starts no other workflow, except a pull request's opening, new commits and reopening, whose `pull_request` run waits for someone to approve it. Ask whether a link is meant to be broken before changing a token.
