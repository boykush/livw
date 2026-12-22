package graph

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/boykush/livw/internal/config"
	"github.com/boykush/livw/internal/workflow"
)

// answers says whether a rule that runs does leads to one that starts on on with
// the condition cond, and checks that each way of asking agrees.
func answers(t *testing.T, does, on, cond string) bool {
	t.Helper()
	sender, problems := workflow.Parse("s.yml", []byte(`on: workflow_dispatch
jobs:
  s:
    runs-on: ubuntu-latest
    steps:
      - run: |
          # livw: Does it.
          `+does+"\n"))
	for _, p := range problems {
		if !strings.Contains(p.String(), "only known when the workflow runs") {
			t.Fatal(does, p)
		}
	}
	receiver, problems := workflow.Parse("r.yml", []byte(`on:
  `+on+`
jobs:
  r:
    if: `+cond+`
    runs-on: ubuntu-latest
    steps:
      - run: |
          # livw: Answers it.
          gh issue comment "$N" --body hi
`))
	if len(problems) > 0 {
		t.Fatal(cond, problems)
	}
	g := Build([]*workflow.Workflow{sender, receiver}, config.Kinds{})
	var s, r *Node
	for _, n := range g.Nodes {
		switch n.Key {
		case "s.s":
			s = n
		case "r.r":
			r = n
		}
	}
	if s == nil || r == nil {
		t.Fatalf("%s / %s: no rules", does, cond)
	}
	next := false
	for _, e := range s.Out {
		if slices.ContainsFunc(g.Next(e), func(l Link) bool { return l.Node == r }) {
			next = true
		} else if !slices.Contains(e.Not, r.Key) && slices.ContainsFunc(r.In, func(p Port) bool { return meets(e.Port, p) }) {
			t.Errorf("%s / %s: %s meets the start but is not marked for the lifecycle", does, cond, e.ID())
		}
	}
	before := false
	for _, p := range r.In {
		if slices.ContainsFunc(g.Before(p, r), func(l Link) bool { return l.Node == s }) {
			before = true
		}
	}
	if next != before {
		t.Errorf("%s / %s: next says %v, before %v", does, cond, next, before)
	}
	return next
}

// What a condition rules out draws no line: what the event does not carry is
// missing, and what the rule raising it writes out is what the condition
// reads. A value only a run knows leaves the line.
func TestConditionsRuleOutLines(t *testing.T) {
	const (
		create = `gh issue create --title x`
		label  = `gh issue edit "$N" --add-label `
		assign = `gh issue edit "$N" --add-assignee `
		mile   = `gh issue edit "$N" --milestone `
	)
	for _, c := range []struct {
		on, cond string
		does     map[string]bool
	}{
		{"issues:\n    types: [opened, labeled]", "github.event.label.name == 'bug'", map[string]bool{
			// A label known only at run time reaches no rule that names one, as before.
			create: false, label + "bug": true, label + "x": false, label + `"$L"`: false,
		}},
		{"issues:\n    types: [labeled]", "github.event.label.name != 'x'", map[string]bool{
			label + "x": false, label + "y": true, label + `"$L"`: true,
		}},
		{"issues:\n    types: [labeled]", "startsWith(github.event.label.name, 'area/')", map[string]bool{
			label + "x": false, label + "area/ui": true, label + `"$L"`: true,
		}},
		{"issues:\n    types: [closed]", "github.event.issue.state_reason == 'completed'", map[string]bool{
			`gh issue close "$N" --reason "not planned"`:                                                false,
			`gh issue close "$N" --duplicate-of 2`:                                                      false,
			`gh issue close "$N"`:                                                                       true,
			`gh issue close "$N" --reason completed`:                                                    true,
			`gh issue close "$N" --reason "$WHY"`:                                                       true,
			`gh api -X PATCH repos/{owner}/{repo}/issues/1 -f state=closed`:                             true,
			`gh api -X PATCH repos/{owner}/{repo}/issues/1 -f state=closed -f state_reason=not_planned`: false,
		}},
		{"issues:\n    types: [closed, labeled]", "github.event.issue.state == 'open'", map[string]bool{
			`gh issue close "$N"`: false, label + "x": true,
		}},
		{"issues", "github.event.issue.state == 'open'", map[string]bool{
			`gh issue close "$N"`: false, `gh issue reopen "$N"`: true, label + "x": true,
		}},
		{"issues:\n    types: [assigned]", "github.event.assignee.login == 'alice'", map[string]bool{
			assign + "bob": false, assign + "alice": true, assign + "@me": true, assign + `"$WHO"`: true,
		}},
		{"issues:\n    types: [milestoned]", "github.event.milestone.title == 'v2'", map[string]bool{
			mile + "v1": false, mile + "v2": true, mile + `"$M"`: true,
		}},
		{"issues:\n    types: [opened]\n  issue_comment:\n    types: [created]", "github.event.comment.body == '/x'", map[string]bool{
			create: false, `gh issue comment "$N" --body /x`: true,
		}},
		// A pull request's are read as an issue's are.
		{"pull_request:\n    types: [opened, labeled]", "github.event.label.name != 'x'", map[string]bool{
			`gh pr edit "$N" --add-label x`: false, `gh pr edit "$N" --add-label y`: true, `gh pr edit "$N" --add-label "$L"`: true,
		}},
		{"pull_request:\n    types: [assigned]", "github.event.assignee.login == 'alice'", map[string]bool{
			`gh pr edit "$N" --add-assignee bob`: false, `gh pr edit "$N" --add-assignee alice`: true,
		}},
		{"pull_request:\n    types: [milestoned]", "github.event.milestone.title == 'v2'", map[string]bool{
			`gh pr edit "$N" --milestone v1`: false, `gh pr edit "$N" --milestone v2`: true,
		}},
		{"pull_request:\n    types: [closed]", "github.event.pull_request.merged && github.event.pull_request.state == 'closed'", map[string]bool{
			`gh pr merge "$N"`: true, `gh pr close "$N"`: false,
		}},
		// Conditions on what only a run knows keep every line there was.
		{"issues:\n    types: [labeled, closed]", "vars.ON == 'yes' && secrets.TOKEN != '' && steps.a.outputs.b == 'c' && github.actor != 'bot'", map[string]bool{
			label + "x": true, `gh issue close "$N" --reason "not planned"`: true,
		}},
	} {
		for does, want := range c.does {
			if got := answers(t, does, c.on, c.cond); got != want {
				t.Errorf("%s\n  %s\n  %s: leads %v, want %v", strings.ReplaceAll(c.on, "\n", " "), c.cond, does, got, want)
			}
		}
	}
}

// What the event does not carry is missing, not unknown: an issue's opening
// carries no label, so a rule that tests the label does not start there.
func TestAnEventCarriesOnlyItsOwnProperties(t *testing.T) {
	w, problems := workflow.Parse("r.yml", []byte(`on:
  issues:
    types: [opened, labeled]
  issue_comment:
  pull_request:
    types: [opened]
jobs:
  r:
    if: github.event.label.name == 'bug' || github.event.comment.body == '/x'
    runs-on: ubuntu-latest
    steps:
      - run: |
          # livw: Answers it.
          gh issue comment "$N" --body hi
`))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	g := Build([]*workflow.Workflow{w}, config.Kinds{})
	var got []string
	for _, p := range g.Nodes[0].In {
		got = append(got, p.ID())
	}
	// An opened issue carries no comment or label, and a pull request neither.
	want := []string{"issues.labeled:bug", "issue_comment.*"}
	if !slices.Equal(got, want) {
		t.Errorf("starts on %v, want %v", got, want)
	}
}

// The lifecycle draws an event apart by what the rule raising it writes out,
// so the values go out with it; one known only at run time does not.
func TestAnEventCarriesWhatItWrites(t *testing.T) {
	for does, want := range map[string]string{
		`gh issue close "$N" --reason "not planned"`: `{"github.event.issue.state_reason":"not_planned"}`,
		`gh issue edit "$N" --add-assignee bob`:      `{"github.event.assignee.login":"bob"}`,
		`gh issue edit "$N" --add-assignee @me`:      `null`,
		`gh issue close "$N" --reason "$WHY"`:        `null`,
	} {
		w, _ := workflow.Parse("s.yml", []byte(`on: workflow_dispatch
jobs:
  s:
    runs-on: ubuntu-latest
    steps:
      - run: |
          # livw: Does it.
          `+does+"\n"))
		g := Build([]*workflow.Workflow{w}, config.Kinds{})
		data, err := json.Marshal(g.Nodes[0].Out[0].Values)
		if err != nil || string(data) != want {
			t.Errorf("%s: writes %s, want %s", does, data, want)
		}
	}
}
