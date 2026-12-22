package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boykush/livw/internal/catalog"
)

const sample = `# Why this rule
# exists.
name: Sample
on:
  issues:
    types: [opened]
env:
  GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
jobs:
  a:
    runs-on: ubuntu-latest
    steps:
      - name: one
        run: |
          echo hi
          # livw: First line,
          # second line.
          gh issue edit 1 --add-label triage
      - name: two
        env:
          GH_TOKEN: ${{ steps.app.outputs.token }}
        run: |
          gh issue view 1
          gh issue close 1
      # livw[graphql addProjectV2ItemById project=Roadmap]: Keeps the roadmap whole.
      - uses: actions/add-to-project@v1
        with:
          github-token: ${{ secrets.PAT }}
      - uses: actions/github-script@v8
        with:
          script: |
            // livw[gh issue comment]: Says thanks.
            await github.rest.issues.createComment({});
            await github.rest.issues.lock({});
`

func TestParse(t *testing.T) {
	w, problems := Parse(".github/workflows/sample.yml", []byte(sample))
	if w.Purpose != "Why this rule exists." || w.Key != "sample" {
		t.Errorf("got %q, %q", w.Purpose, w.Key)
	}
	steps := w.Jobs[0].Steps
	a := steps[0].Actions[0]
	if a.Purpose != "First line, second line." {
		t.Errorf("purpose %q", a.Purpose)
	}
	lines := strings.Split(sample, "\n")
	for _, s := range steps {
		for _, a := range s.Actions {
			if !strings.Contains(lines[a.Line-1], a.Raw) && !a.Unread {
				t.Errorf("%q is not on line %d", a.Raw, a.Line)
			}
		}
	}
	for i, want := range []Token{TokenActions, TokenOther, TokenOther, TokenActions} {
		if steps[i].Token != want {
			t.Errorf("step %d acts with %s, want %s", i, steps[i].Token, want)
		}
	}
	if k := steps[2].Actions[0].Op.Effects[0].Kind; k != catalog.Project {
		t.Errorf("an action with no script: got %s", k)
	}
	if len(problems) != 2 {
		t.Fatalf("problems: %v", problems)
	}
	for i, want := range []string{"`gh issue close 1` is for", "does not read JavaScript: name what issues.lock does"} {
		if !strings.Contains(problems[i].Message, want) || problems[i].Fatal {
			t.Errorf("got %v, want %s", problems[i], want)
		}
	}
}

// step reads a one-step workflow around a script.
func step(t *testing.T, script string) ([]Action, []Problem) {
	t.Helper()
	src := "on: issues\njobs:\n  a:\n    steps:\n      - env:\n          LABEL: ready\n          REPO: ${{ github.repository }}\n          N: ${{ github.event.issue.number }}\n        run: |\n"
	for _, l := range strings.Split(script, "\n") {
		src += "          " + l + "\n"
	}
	w, problems := Parse("x.yml", []byte(src))
	return w.Jobs[0].Steps[0].Actions, problems
}

func TestShell(t *testing.T) {
	for name, c := range map[string]struct {
		script string
		want   []string // kind:argument, or "unread"
	}{
		"continued line":    {"gh issue edit \"$N\" \\\n  --add-label \"$LABEL\" \\\n  --remove-label 'in progress'", []string{"label:ready", "unlabel:in progress"}},
		"known at run time": {"gh issue edit 1 --add-label \"$OTHER\"", []string{"label:$OTHER"}},
		"expression":        {"gh issue edit ${{ github.event.issue.number }} --add-label a", []string{"label:a"}},
		"loop and pipe":     {"gh issue list --label stale --json number --jq '.[].number' | while read -r n; do\n  gh issue close \"$n\"\ndone", []string{"read:stale", "close:"}},
		"xargs":             {"echo 1 | xargs -n1 gh issue reopen", []string{"reopen:"}},
		"substitution":      {"url=$(gh issue create --title x --label docs)", []string{"open:", "label:docs"}},
		"rest":              {"gh api --method POST \"repos/$REPO/issues/$N/labels\" -f 'labels[]=ready' --silent", []string{"label:ready"}},
		"rest, one name":    {"gh api -XPATCH repos/$OTHER/issues/$N -f state=closed", []string{"close:"}},
		"only a lookup":     {"gh issue view 1 --json labels -q .labels", nil},
		"not issues":        {"gh pr checkout 1\ngh pr create --dry-run --title x\ngh api repos/$REPO/commits/$SHA/pulls\ngh api repos/$REPO/pulls/1/reactions -f content=heart\ngh api user", nil},
		"pull requests":     {"gh pr merge 1 --squash\ngh pr edit 1 --add-label ready\ngh api repos/$REPO/pulls", []string{"pr-merge:", "pr-label:ready"}},
		"text, not a call":  {"cat <<EOF\n# livw: not a comment\ngh issue close 1\nEOF\necho 'gh issue close 1'", nil},
		"graphql":           {"gh api graphql -f query='mutation { closeIssue(input: {issueId: \"x\"}) { issue { id } } }'", []string{"unread"}},
		"project":           {"item=$(gh project item-add 1 --owner o --url \"$URL\" --format json --jq .id)\ngh project item-edit --id \"$item\" --project-id \"$P\" \\\n  --field-id \"$F\" --single-select-option-id \"$O\"\ngh project field-list 1 --owner o", []string{"project:1", "project:"}},
		"graphql lookup":    {"gh api graphql -f query='{ viewer { login } }'", nil},
		"unknown option":    {"gh issue edit 1 --frob x", []string{"unread"}},
	} {
		actions, _ := step(t, c.script)
		var got []string
		for _, a := range actions {
			if a.Unread {
				got = append(got, "unread")
			}
			for _, e := range a.Op.Effects {
				got = append(got, string(e.Kind)+":"+e.Arg)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

func TestGraphQLOnAProjectPointsToGhProject(t *testing.T) {
	_, problems := step(t, "gh api graphql -f query='mutation { addProjectV2ItemById(input: {projectId: \"p\", contentId: \"c\"}) { item { id } } }'")
	if len(problems) != 1 || !strings.Contains(problems[0].Message, "gh project item-add, item-edit") {
		t.Errorf("got %v", problems)
	}
	_, problems = step(t, "gh api graphql -f query='mutation { closeIssue(input: {issueId: \"x\"}) { issue { id } } }'")
	if len(problems) != 1 || strings.Contains(problems[0].Message, "gh project") {
		t.Errorf("got %v", problems)
	}
}

func TestPurposeBelongsToTheCallBelow(t *testing.T) {
	actions, problems := step(t, "# livw: Only these.\ngh issue list --label a | while read -r n; do\n  # livw: Done waiting.\n  gh issue close \"$n\"\ndone\n# livw[gh issue pin]: By hand.\n./pin.sh")
	var got []string
	for _, a := range actions {
		got = append(got, a.Purpose)
	}
	if want := []string{"Only these.", "Done waiting.", "By hand."}; !slices.Equal(got, want) || len(problems) > 0 {
		t.Errorf("got %q, %v", got, problems)
	}
}

func TestCommentThatFitsNoCallIsFatal(t *testing.T) {
	for script, want := range map[string]string{
		"# livw: Why.\necho hi\ngh issue close 1": "no call about issues starts below",
		"# livw[gh issue frob]: Why.\n./x.sh":     "frob",
	} {
		_, problems := step(t, script)
		if len(problems) == 0 || !problems[0].Fatal || !strings.Contains(problems[0].Message, want) || problems[0].Line != 10 {
			t.Errorf("%q: %+v", script, problems)
		}
	}
}

func TestJoinJapaneseWithoutSpaces(t *testing.T) {
	if got := join("報告者の", "返事を待つ"); got != "報告者の返事を待つ" {
		t.Error(got)
	}
}

func TestPurposeIsTheFirstParagraph(t *testing.T) {
	for header, want := range map[string]string{
		"# One line,\n# wrapped.\n#\n# Why it exists\n# -----": "One line, wrapped.",
		"#\n# After a blank.":                       "After a blank.",
		"# One.\n\n# Two.":                          "One.",
		"# yaml-language-server: $schema=x\n# One.": "One.",
		"# meta: {}\n# This file was generated. DO NOT EDIT.\n#\n# What for.": "",
		"# What for.\n\n# Code generated by x. DO NOT EDIT.":                  "",
		"": "",
	} {
		w, _ := Parse("a.yml", []byte(header+"\nname: A\non: issues\njobs: {}\n"))
		if w.Purpose != want {
			t.Errorf("%q: got %q, want %q", header, w.Purpose, want)
		}
	}
}

func TestCompositeActionsAreReadInPlace(t *testing.T) {
	root := t.TempDir()
	write := func(path, text string) {
		t.Helper()
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".github/actions/mark/action.yml", `inputs:
  label:
    required: true
  token:
    default: ${{ github.token }}
runs:
  using: composite
  steps:
    - if: inputs.quiet != 'true'
      shell: bash
      env:
        GH_TOKEN: ${{ inputs.token }}
      run: |
        # livw: Tells where it stands.
        gh issue edit "$NUMBER" --add-label "${{ inputs.label }}"
    - uses: ./.github/actions/mark
      with:
        label: again
`)
	write(".github/actions/node/action.yml", "runs:\n  using: node20\n  main: index.js\n")
	write(".github/workflows/w.yml", `# livw: enabled
on:
  issues:
    types: [opened]
jobs:
  j:
    runs-on: ubuntu-latest
    steps:
      - uses: ./.github/actions/mark
        if: github.event.issue.state == 'open'
        with:
          label: triage
          token: ${{ secrets.PAT }}
      # livw[gh issue close]: Ends it.
      - uses: ./.github/actions/mark
        with:
          label: unused
      - uses: ./.github/actions/node
      - uses: ./.github/actions/missing
`)
	flows, problems, err := Load(root)
	if err != nil || len(problems) > 0 {
		t.Fatal(err, problems)
	}
	var got []string
	for _, s := range flows[0].Jobs[0].Steps {
		for _, a := range s.Actions {
			got = append(got, fmt.Sprintf("%s:%d %s [%s] if %s", a.File, a.Line, a.Raw, s.Token, s.If))
		}
	}
	const file = ".github/actions/mark/action.yml"
	// The action using itself is not opened a second time.
	want := []string{
		file + ":15 gh issue edit $NUMBER --add-label triage [other] if (github.event.issue.state == 'open') && (inputs.quiet != 'true')",
		":14 gh issue close [unknown] if ",
	}
	if !slices.Equal(got, want) {
		t.Errorf("read\n%s", strings.Join(got, "\n"))
	}
}

// A rule's purpose is the comment above its job.
func TestJobPurpose(t *testing.T) {
	src := "# The file's context.\nname: Group\non: issues\njobs:\n  # Seen by someone.\n  # Background goes here.\n  a:\n    steps: []\n  b:\n    steps: []\n"
	w, problems := Parse("w.yml", []byte(src))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	if w.Jobs[0].Purpose != "Seen by someone. Background goes here." || w.Jobs[1].Purpose != "" {
		t.Errorf("purposes %q, %q", w.Jobs[0].Purpose, w.Jobs[1].Purpose)
	}
}

func TestHead(t *testing.T) {
	for _, c := range []struct {
		name, src string
		want      bool
		problems  []int // lines
	}{
		{"enabled above name", "# livw: enabled\nname: x\non: issues\n", true, nil},
		{"among other comments", "# Why.\n#\n# livw: enabled  \nname: x\non: issues\n", true, nil},
		{"above the first key, with no name", "# livw: enabled\non: issues\njobs: {}\n", true, nil},
		{"after a key above name", "on: issues\n# livw: enabled\nname: x\n", true, nil},
		{"absent", "name: x\non: issues\n", false, nil},
		{"disabled", "# livw: disabled\nname: x\n", false, nil},
		{"below name", "name: x\n# livw: enabled\non: issues\n", false, nil},
		{"below the first key, with no name", "on: issues\n# livw: enabled\njobs: {}\n", false, nil},
		{"indented", "  # livw: enabled\nname: x\n", false, nil},
		{"in a script", "on: issues\njobs:\n  a:\n    steps:\n      - run: |\n          # livw: enabled\n", false, nil},
		{"another value", "# livw: on\nname: x\n", false, []int{1}},
		{"a purpose", "# livw: Keeps the board tidy.\nname: x\n", false, []int{1}},
		{"bare", "# livw\nname: x\n", false, []int{1}},
		{"without a space", "#livw: enabled\nname: x\n", false, []int{1}},
		{"trailing text", "# livw: enabled, mostly\nname: x\n", false, []int{1}},
		{"said twice", "# livw: enabled\n# livw: disabled\nname: x\n", false, []int{2}},
		{"enabled, with another value", "# livw: enabled\n# livw: yes\nname: x\n", true, []int{2}},
	} {
		got, problems := Head("w.yml", []byte(c.src))
		var lines []int
		for _, p := range problems {
			lines = append(lines, p.Line)
			if p.Fatal {
				t.Errorf("%s: %v is fatal", c.name, p)
			}
		}
		if got != c.want || !slices.Equal(lines, c.problems) {
			t.Errorf("%s: got %v, %v", c.name, got, problems)
		}
	}
}

// A workflow not enabled is not livw's: none of its rules are read, nor what
// it leaves unsaid. Only YAML that cannot be read at all, and a head line that
// is no marker, is told, and neither stops a build.
func TestLoadReadsOnlyEnabledWorkflows(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, Dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"rule.yml":   "# livw: enabled\n# Why it exists.\nname: Rule\non: issues\njobs:\n  a:\n    steps: []\n",
		"ci.yml":     "name: CI\non: issues\njobs:\n  a:\n    steps:\n      - run: gh issue close 1\n",
		"broken.yml": "name: x\non: [push\n",
		"off.yml":    "# livw: disabled\nname: Off\non: issues\njobs:\n  a:\n    steps:\n      - run: gh issue close 1\n",
		"odd.yml":    "# livw: maybe\nname: Odd\non: issues\n",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	flows, problems, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(flows) != 1 || flows[0].Key != "rule" || flows[0].Purpose != "Why it exists." {
		t.Errorf("read %v", flows)
	}
	var told []string
	for _, p := range problems {
		told = append(told, fmt.Sprintf("%s:%d %v", p.File, p.Line, p.Fatal))
	}
	slices.Sort(told)
	if want := []string{".github/workflows/broken.yml:1 false", ".github/workflows/odd.yml:1 false"}; !slices.Equal(told, want) {
		t.Errorf("problems %v", problems)
	}
}

// The Status an annotation names and the one the step's env sets are one fact
// written twice, so they have to agree.
func TestStatusAgreesWithTheStepsEnv(t *testing.T) {
	src := `on: issues
jobs:
  j:
    steps:
      - env:
          STATUS: Todo
        run: |
          # livw[graphql updateProjectV2ItemFieldValue project=p field=Status option=Done]: Marks it.
          gh api graphql -f query=x
      - env:
          STATUS: In progress
        run: |
          # livw[graphql updateProjectV2ItemFieldValue project=p]: Marks it.
          gh api graphql -f query=x
      - env:
          STATUS: Todo
        run: |
          # livw[graphql updateProjectV2ItemFieldValue project=p field=Phase option=Done]: Phases it.
          gh api graphql -f query=x
`
	w, problems := Parse("w.yml", []byte(src))
	var got []string
	for _, p := range problems {
		got = append(got, p.String())
	}
	want := []string{
		"w.yml:8: option=Done differs from the step's STATUS: Todo",
		`w.yml:13: the step sets STATUS: In progress, so write it in the annotation: livw[graphql updateProjectV2ItemFieldValue project=p field=Status option="In progress"]`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if a := w.Jobs[0].Steps[1].Actions[0]; a.Op.Field != catalog.StatusField || a.Op.Arg(catalog.Option) != "In progress" {
		t.Errorf("the env's Status is not filled in: %+v", a.Op)
	}
}

// gh workflow run starts another workflow, named by its file or its name. Load
// gives each the name a workflow_run waits for, whether livw reads that
// workflow or not.
func TestDispatchesAreNamed(t *testing.T) {
	for args, want := range map[string]Dispatch{
		"gh workflow run release.yml --ref v1":            {Workflow: "release.yml"},
		"gh workflow run --ref=v1 Release":                {Workflow: "Release"},
		"gh workflow run -f version=v1 -R $GH_REPO build": {Workflow: "build"},
		"gh workflow run -R other/repo release.yml":       {},
		"gh workflow run $WORKFLOW":                       {},
		"gh workflow list":                                {},
		// The API starts a workflow by its file, as gh workflow run does.
		"gh api -X POST repos/{owner}/{repo}/actions/workflows/release.yml/dispatches -f ref=main": {Workflow: "release.yml"},
		"gh api repos/$GITHUB_REPOSITORY/actions/workflows/deploy.yaml/dispatches -f ref=v1":       {Workflow: "deploy.yaml"},
		"gh api /repos/$GH_REPO/actions/workflows/release.yml/dispatches -f ref=main":              {Workflow: "release.yml"},
		"gh api repos/{owner}/{repo}/actions/workflows/1234/dispatches -f ref=main":                {},
		"gh api repos/{owner}/{repo}/actions/workflows/$ID/dispatches -f ref=main":                 {},
		"gh api repos/other/repo/actions/workflows/release.yml/dispatches -f ref=main":             {},
		"gh api repos/{owner}/{repo}/actions/workflows/release.yml/dispatches":                     {},
		// repository_dispatch is raised by its event_type.
		"gh api repos/{owner}/{repo}/dispatches -f event_type=deploy":                     {Event: "deploy"},
		"gh api -X POST /repos/$GITHUB_REPOSITORY/dispatches -f event_type=deploy -f x=y": {Event: "deploy"},
		"gh api repos/{owner}/{repo}/dispatches -f event_type=$TYPE":                      {},
		"gh api repos/{owner}/{repo}/dispatches --input payload.json":                     {},
		"gh api repos/acme/other/dispatches -f event_type=deploy":                         {},
		"gh api repos/{owner}/{repo}/issues -f title=x":                                   {},
	} {
		got, ok := dispatched(strings.Fields(args))
		if got != want || ok != (want != Dispatch{}) {
			t.Errorf("%s: got %+v, %v", args, got, ok)
		}
	}

	root := t.TempDir()
	dir := filepath.Join(root, Dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"tag.yml": "# livw: enabled\nname: Tag\non: workflow_dispatch\njobs:\n  a:\n    steps:\n      - run: |\n" +
			"          gh workflow run release.yml --ref \"$VERSION\"\n          gh workflow run Deploy\n          gh workflow run unnamed.yml\n",
		"release.yml": "name: Release\non: workflow_dispatch\njobs: {}\n",
		"unnamed.yml": "on: workflow_dispatch\njobs: {}\n",
		"done.yml":    "# livw: enabled\nname: Done\non:\n  workflow_run:\n    workflows: [Release]\n    types: [completed]\njobs: {}\n",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	flows, problems, err := Load(root)
	if err != nil || len(problems) > 0 {
		t.Fatal(err, problems)
	}
	for _, w := range flows {
		switch w.Key {
		case "tag":
			var got []string
			for _, d := range w.Jobs[0].Dispatches() {
				got = append(got, d.Workflow)
			}
			if want := []string{"Release", "Deploy", ".github/workflows/unnamed.yml"}; !slices.Equal(got, want) {
				t.Errorf("starts %v, want %v", got, want)
			}
		case "done":
			if tr := w.Triggers[0]; !slices.Equal(tr.Workflows, []string{"Release"}) || !slices.Equal(tr.Types, []string{"completed"}) {
				t.Errorf("waits for %+v", tr)
			}
		}
	}

	_, problems = Parse("w.yml", []byte("on:\n  workflow_run:\n    workflows: [X]\n    types: [finished]\njobs: {}\n"))
	if len(problems) != 1 || !problems[0].Fatal {
		t.Errorf("an unknown activity of workflow_run: %v", problems)
	}
}

// A type an event does not have is a mistake in on:, for every event livw
// knows. A dispatch's types are its sender's to name.
func TestActivityTypesAreChecked(t *testing.T) {
	for on, want := range map[string]string{
		"release:\n    types: [published, released]":            "",
		"release:\n    types: [publish]":                        `release has no activity type "publish"`,
		"check_run:\n    types: [complete]":                     `check_run has no activity type "complete"`,
		"pull_request_target:\n    types: [closed, milestoned]": "",
		"pull_request_target:\n    types: [merged]":             `pull_request_target has no activity type "merged"`,
		"push:\n    types: [created]":                           "push has no activity types",
		"repository_dispatch:\n    types: [deploy, rollback]":   "",
		"issues:\n    types: [open]":                            `issues has no activity type "open"`,
		"made_up:\n    types: [anything]":                       "",
	} {
		_, problems := Parse("x.yml", []byte("on:\n  "+on+"\njobs: {}\n"))
		switch {
		case want == "" && len(problems) > 0:
			t.Errorf("%q: %v", on, problems)
		case want != "" && (len(problems) != 1 || problems[0].Message != want || !problems[0].Fatal):
			t.Errorf("%q: %v, want %s", on, problems, want)
		}
	}
}

// Starting on an event of an issue's life makes a workflow about issues; one
// that starts on a release or a check and leaves issues alone is not.
func TestAboutIssues(t *testing.T) {
	for on, want := range map[string]bool{
		"issues": true, "issue_comment": true, "pull_request": true, "pull_request_target": true,
		"release": false, "check_run": false, "status": false, "discussion": false, "push": false,
	} {
		w, _ := Parse("x.yml", []byte("on: "+on+"\njobs:\n  a:\n    steps:\n      - run: echo hi\n"))
		if w.AboutIssues() != want {
			t.Errorf("%s: about issues %v", on, !want)
		}
	}
}

// ${{ }} round a part of an if: makes GitHub read it all as text, which always
// holds: the check says so, and how to write it.
func TestPartialExpressionIsReported(t *testing.T) {
	for _, cond := range []string{"${{ github.actor == 'a' }} && ${{ github.event.action == 'b' }}", "${{ github.event.label.name }} == 'y'"} {
		src := "on: issues\njobs:\n  a:\n    if: " + cond + "\n    steps:\n      - run: |\n          # livw: Seen first.\n          gh issue pin 1\n"
		_, problems := Parse("a.yml", []byte(src))
		if len(problems) != 1 || !strings.Contains(problems[0].Message, "always holds") {
			t.Errorf("%s: %v", cond, problems)
		}
	}
}
