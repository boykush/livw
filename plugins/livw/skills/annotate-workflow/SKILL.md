---
name: annotate-workflow
description: Write and review the livw comments in GitHub Actions workflows. Use when adding or changing a workflow under .github/workflows that acts on issues, when `livw check` reports a problem, or when asked whether the comments still match the scripts.
---

# Annotate a workflow for livw

livw draws a team's rules from comments in its workflows. A comment that says something the script does not do becomes a rule the team does not have, so the script is always the source: read it first, and change the comment to match. Change the script only when asked to.

## The form

```yaml
# Nobody starts on an issue that has not been read.   <- why the rule exists
name: Triage every new issue                          # <- the rule, as a sentence
...
      - run: |
          # livw: gh issue edit --add-label triage
          # Marks the issue as waiting to be read.
          gh issue edit "$NUMBER" --add-label triage
```

- Put the marked line right above the call it describes, one for each call that changes something. In JavaScript it starts with `//`.
- Write the operation as the call is made: `gh issue …`, `gh api -X <METHOD> <path> -f key=value`, or `graphql <mutation>`. For an Octokit call, write the REST call it makes.
- Keep the options that say what changes, such as labels and assignees. Leave out issue numbers, titles and bodies.
- For a step that only `uses:` an action, put the comment in the YAML above the step.
- If a script picks its issues by label, annotate that too: `# livw: gh issue list --label needs-info`. It tells livw which state the issues come from.

## The purpose

Say why the team does this, not what the call does: livw already draws that. "Adds the triage label" says nothing new. "Marks the issue as waiting to be read" does. If neither the code nor its history tells you why, ask. Do not make up a reason.

Write it in the language the workflow's other comments are in.

## One workflow, one transition

A workflow that moves an issue from one state to the next reads as one rule. If a file holds several unrelated ones, say so and suggest splitting it. Do not split it unasked.

## Check

1. Run `livw check`. It finds operations livw does not know, and `gh issue` commands that a step's script and its comments do not share.
2. Read what it cannot judge: REST, GraphQL and Octokit calls, scripts kept in other files, labels that differ between comment and call, and whether each purpose is still true.
3. Look at the broken links in `livw serve`. GITHUB_TOKEN starts no other workflow. Ask whether a link is meant to be broken before changing a token.
