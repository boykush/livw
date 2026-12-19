---
# livw: enabled
# A request that plainly fits the roadmap need not wait for the weekly review.
name: Feature requests
description: When a feature awaits a decision, an agent weighs it and may accept it
on:
  issues:
    types: [labeled]
    names: [needs-decision]
if: contains(github.event.issue.labels.*.name, 'feature')
permissions:
  contents: read
  issues: read
tools:
  github:
    toolsets: [issues]
safe-outputs:
  github-app:
    client-id: ${{ vars.APP_ID }}
    private-key: ${{ secrets.APP_PRIVATE_KEY }}
  # Leaves its reasoning for the reviewers.
  add-comment:
  # Accepts what plainly fits, which readies it.
  add-labels:
    allowed: [accepted]
---

# Weigh a feature request

Read issue #${{ github.event.issue.number }} and the roadmap in `docs/roadmap.md`.

- If the request plainly fits a goal on the roadmap, add the `accepted` label.
- Either way, comment with the goal it serves, or why it is left to the weekly review.
