# livw

A living Definition of Workflow, read from your GitHub Actions.

[Site](https://boykush.github.io/livw/) | [日本語](https://boykush.github.io/livw/ja/) | [Demo](https://boykush.github.io/livw/demo/)

livw turns `.github/workflows` into a static site. Each workflow is one rule. The site shows what starts it, what it does to an issue and why, and how the rules lead from one to the next.

This is a prototype. It follows `issues` and `issue_comment`.

```bash
# livw: Marks the issue as waiting to be read.
gh issue edit "$NUMBER" --add-label triage
```

livw reads what a script does from the script, so a comment only says why. Where it cannot read the call, the comment names the operation too:

```js
// livw[gh issue edit --add-label triage]: Marks the issue as waiting to be read.
await markUnread(issue);
```

`livw --help` describes the form, and `livw check` lists what is left unsaid. [annotate-workflow](plugins/livw/skills/annotate-workflow/SKILL.md) is the skill that has a coding agent write the comments, and [internal/catalog](internal/catalog) is the list of operations and events livw knows.

## Try it

```bash
go run . serve -C examples/en
```

To give your coding agent the skill:

```
/plugin marketplace add boykush/livw
/plugin install livw@livw-claude-code-plugins
```

`mise run site` assembles the landing page and the demo in English and Japanese under `_site/`, and `mise run check` runs every check.

## Limits

- `gh issue` and `gh api` calls are read in bash and sh. GraphQL, JavaScript and other shells need `livw[…]`.
- Scripts are read only where they are written in the workflow file. A script in a file of its own is not followed.
- A value is known when the script or an `env:` writes it out. Nothing is run to find one.
- Conditions are read from `if:`. A branch inside a script is not.

## License

[MIT](LICENSE)
