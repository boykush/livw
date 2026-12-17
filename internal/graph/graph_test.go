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
