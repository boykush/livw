# livw

A living Definition of Workflow, read from your GitHub Actions.

[Site](https://boykush.github.io/livw/) | [日本語](https://boykush.github.io/livw/ja/) | [Demo](https://boykush.github.io/livw/demo/)

livw turns `.github/workflows` into a static site. Each job is one rule: what starts it, what it tests and what it does to an issue, and what for. The site shows the rules and how they lead from one to the next.

livw reads a workflow only when its file asks for it, with a line `# livw: enabled` above `name:`. CI, releases and the other workflows that are no rules of the team stay out of the site. `# livw: disabled` says the same as no line at all.

```yaml
# livw: enabled
name: Triage
```

This is a prototype. It follows `issues` and `issue_comment`.

```bash
# livw: Tells unread issues apart.
gh issue edit "$NUMBER" --add-label triage
```

livw reads what a script does from the script, so a comment says what the call is for. Where it cannot read the call, the comment names the operation too:

```js
// livw[gh issue edit --add-label triage]: Tells unread issues apart.
await markUnread(issue);
```

`livw --help` describes the form, and `livw check` lists what is left unsaid. [annotate-workflow](plugins/livw/skills/annotate-workflow/SKILL.md) is the skill that has a coding agent write the comments, and [internal/catalog](internal/catalog) is the list of operations and events livw knows.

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

`livw apply` creates the declared resources missing on GitHub and brings the others up to date. It never deletes: what is on GitHub and not declared is listed and left as it is, and `--dry-run` prints the changes without making them. It takes the token from `GH_TOKEN` or `GITHUB_TOKEN` and the repository from `GITHUB_REPOSITORY` or the git remote. [apply.yml](.github/workflows/apply.yml) runs it whenever a declaration changes on main.

### Labels

`.github/livw/labels.yaml` lists the labels; in a workflow, applying them needs `issues: write`:

```yaml
- name: triage
  color: fbca04 # six hex digits, quoted if it starts with #; ededed when left out
  description: Not read yet
```

`livw apply` sets each declared label's color and description to what it declares. With the file in place, `livw check` reports a label the workflows add, take off, test for or start on that it does not declare.

`mise run site` assembles the landing page and the demo in English and Japanese under `_site/`, and `mise run check` runs every check.

## Limits

- `gh issue` and `gh api` calls are read in bash and sh. GraphQL, JavaScript and other shells need `livw[…]`.
- Scripts are read where they are written in the workflow file, and in a composite action the workflow uses from its own repository (`uses: ./…`). A script in a file of its own, or an action from elsewhere, is not followed.
- A value is known when the script or an `env:` writes it out. Nothing is run to find one.
- A cron livw has no sure words for, such as one that names a month, is shown as written. A zone that changes its clocks has no one local time for a cron, so its times stay in UTC.
- Conditions are read from `if:`. A branch inside a script is not.

## License

[MIT](LICENSE)
