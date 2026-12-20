package graph

import (
	"fmt"
	"slices"
	"testing"

	"github.com/boykush/livw/internal/config"
	"github.com/boykush/livw/internal/workflow"
)

func from(t *testing.T, cond string) []string {
	t.Helper()
	src := fmt.Sprintf(`on:
  issues:
    types: [labeled, opened]
jobs:
  j:
    if: >-
      %s
    runs-on: ubuntu-latest
    steps:
      - run: |
          # livw: Marks it done.
          gh issue edit "$N" --add-label done
`, cond)
	w, problems := workflow.Parse("w.yml", []byte(src))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	g := Build([]*workflow.Workflow{w}, config.Kinds{Labels: []string{"bug", "feature"}})
	var out []string
	for _, p := range g.Nodes[0].From {
		out = append(out, p.Arg)
	}
	return out
}

func TestStatesAConditionAsksFor(t *testing.T) {
	const has = "contains(github.event.issue.labels.*.name, '%s')"
	p, q, r, bug := fmt.Sprintf(has, "p"), fmt.Sprintf(has, "q"), fmt.Sprintf(has, "r"), fmt.Sprintf(has, "bug")
	for cond, want := range map[string][]string{
		p + " && " + q:                                   {"p", "q"},
		p + " || " + q:                                   {"p", "q"}, // either one lets it run
		"(" + p + " || " + q + ") && " + r:               {"p", "q", "r"},
		p + " && !" + q:                                  {"p"}, // a label that has to be missing is no state to be in
		"!" + p + " || !" + q:                            nil,
		p + " || " + bug:                                 {"p"}, // only for the kinds that are no bug
		p + " || github.event.action == 'opened'":        {"p"},
		p + " || contains(github.event.issue.body, 'x')": nil, // may run without it
	} {
		if got := from(t, cond); !slices.Equal(got, want) {
			t.Errorf("%s: from %v, want %v", cond, got, want)
		}
	}
}

// A push to the default branch alone is a pull request's merge, and starts
// where a rule on the closing that tests the merge does. Any other push is a
// push, and the workflow still sees the push it starts on.
func TestPushToTheDefaultBranchIsAMerge(t *testing.T) {
	const job = `
jobs:
  j:
    if: github.event_name == 'push'
    runs-on: ubuntu-latest
    steps:
      - run: |
          # livw: Marks it merged.
          gh issue edit "$N" --add-label merged
`
	for on, want := range map[string]string{
		"push:\n    branches: [main]":                   "pull_request.closed",
		"push:\n    branches: main":                     "pull_request.closed",
		"push:\n    branches: [develop]":                "push",
		"push:\n    branches: [main, develop]":          "push",
		"push:\n    tags: ['v*']":                       "push",
		"push:\n    branches: [main]\n    tags: ['v*']": "push",
		"push:\n    paths: ['src/**']":                  "push",
		"push":                                          "push",
	} {
		w, problems := workflow.Parse("w.yml", []byte("on:\n  "+on+job))
		if len(problems) > 0 {
			t.Fatal(problems)
		}
		workflow.ReadMerges([]*workflow.Workflow{w}, "main")
		g := Build([]*workflow.Workflow{w}, config.Kinds{})
		if len(g.Nodes) != 1 || len(g.Nodes[0].In) != 1 || g.Nodes[0].In[0].Event != want {
			t.Errorf("%q: starts on %+v, want %s", on, g.Nodes, want)
		}
	}

	closed, problems := workflow.Parse("c.yml", []byte(`on:
  pull_request:
    types: [closed]
jobs:
  j:
    if: github.event.pull_request.merged == true
    runs-on: ubuntu-latest
    steps:
      - run: |
          # livw: Marks it merged.
          gh issue edit "$N" --add-label merged
`))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	pushed, _ := workflow.Parse("p.yml", []byte("on:\n  push:\n    branches: [trunk]"+job))
	flows := []*workflow.Workflow{closed, pushed}
	workflow.ReadMerges(flows, "trunk")
	g := Build(flows, config.Kinds{})
	if len(g.Nodes) != 2 || g.Nodes[0].In[0].ID() != g.Nodes[1].In[0].ID() {
		t.Errorf("a merge is drawn in two places: %+v", g.Nodes)
	}
}
