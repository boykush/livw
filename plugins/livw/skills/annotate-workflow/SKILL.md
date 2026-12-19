---
name: annotate-workflow
description: Write and review the livw comments in GitHub Actions workflows. Use when adding or changing a workflow under .github/workflows that acts on issues, when `livw check` reports a problem, or when asked whether the comments still match the scripts.
---

# Annotate a workflow for livw

livw draws a team's rules from its workflows. It reads what a script does from the script itself. What it cannot read is what a call is for, and that is what the comments say. Change the script only when asked to.

## The form

```yaml
# Nothing starts unread.                             <- what the rule is for, in one short sentence
name: When an issue is opened, queue it for triage   # <- the rule: when what happens, what is done
...
      - run: |
          # livw: Tells unread issues apart.
          gh issue edit "$NUMBER" --add-label triage
```

- Put the comment right above the statement that makes the call, one for each call that changes something. More comment lines below it continue the purpose.
- Do not write the operation when livw can read it: a `gh issue` or `gh api` call in bash or sh.
- Also comment a `gh issue list --label …` that picks the issues a script works on. It tells livw which state they come from.

Name the operation in brackets only where livw cannot read it:

```js
// livw[gh issue edit --add-label triage]: Tells unread issues apart.
await markUnread(issue);
```

- That is the case for GraphQL, JavaScript, other shells, a script in another file, a label only known at run time, and a step that only `uses:` an action. For the last one, put the comment in the YAML above the step.
- Write `gh issue …`, `gh api -X <METHOD> <path> -f key=value`, or `graphql <mutation>`. For an Octokit call, write the REST call it makes.
- Keep the options that say what changes, such as labels and assignees. Leave out issue numbers, titles and bodies.

## The purpose

Say what the call is for, not what it does: livw already draws that. "Adds the triage label" says nothing new. "Tells unread issues apart" does. If neither the code nor its history tells you what it is for, ask. Do not make one up.

Keep it to one short sentence, since the site shows it in a table cell. Name the workflow as its rule, what happens and then what is done, short enough to read in a list: the conditions have a place of their own on the page. Name jobs after the case they handle, such as "No steps". Write it in the language the workflow's other comments are in.

## One workflow, one transition

A workflow that moves an issue from one state to the next reads as one rule. If a file holds several unrelated ones, say so and suggest splitting it. Do not split it unasked.

## Check

1. Run `livw check`. It lists the operations with no purpose, the calls livw could not read, and the comments that fit no call.
2. Read what it cannot judge: whether each `livw[…]` still matches the code below it, and whether each purpose is still true.
3. Look at the broken links in `livw serve`. GITHUB_TOKEN starts no other workflow. Ask whether a link is meant to be broken before changing a token.
