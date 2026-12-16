# livw

Living Workflow: the rules your team works by, read from the GitHub Actions workflows that carry them out.

livw turns `.github/workflows` into a static site. Each workflow is one rule. The site shows what starts it, what it does to an issue and why, and how the rules lead from one to the next.

This is a prototype. It follows `issues` and `issue_comment`.

```yaml
# livw: gh issue edit --add-label triage
# Marks the issue as waiting to be read.
gh issue edit "$NUMBER" --add-label triage
```

The first line names the operation, and the lines below say what it is for. `livw --help` describes the form, [annotate-workflow](skills/annotate-workflow/SKILL.md) is the skill that has a coding agent write it, and [internal/catalog](internal/catalog) is the list of operations and events livw knows.

## Try it

```bash
go run . serve -C examples/en
```

`mise run site` assembles the landing page and the demo in English and Japanese under `_site/`, and `mise run check` runs every check.

## Limits

- Scripts are read only where they are written in the workflow file. A script in a file of its own is not followed.
- Conditions are read from `if:`. A branch inside a script is not.

## License

[MIT](LICENSE)
