package graph

import (
	"slices"
	"testing"

	"github.com/boykush/livw/internal/workflow"
)

func TestLabels(t *testing.T) {
	src := `on:
  issues:
    types: [labeled]
  pull_request:
    types: [labeled]
jobs:
  first:
    if: github.event.label.name == 'triage' && contains(github.event.issue.labels.*.name, 'bug')
    runs-on: ubuntu-latest
    steps:
      - if: contains(github.event.pull_request.labels.*.name, 'release/merged')
        run: |
          # livw: Asks for steps.
          gh issue edit "$N" --add-label needs-info --remove-label triage
          # livw: Picks up the stale ones.
          gh issue list --label stale
          # livw: Known when it runs.
          gh issue edit "$N" --add-label "$LABEL"
  second:
    needs: first
    runs-on: ubuntu-latest
    steps:
      - run: |
          # livw: Readies it.
          gh issue edit "$N" --add-label ready
          # livw: Hands the pull request to review.
          gh pr edit "$N" --add-label review --remove-label wip
          # livw: Picks up the pull requests waiting.
          gh pr list --label waiting
`
	// Only the dynamic label is reported, and it is no business of this test.
	w, problems := workflow.Parse("w.yml", []byte(src))
	if len(problems) != 1 {
		t.Fatal(problems)
	}
	var got []string
	for _, u := range Labels([]*workflow.Workflow{w}) {
		got = append(got, u.Label)
	}
	// One use for each place; second inherits first's condition but names none.
	want := []string{"triage", "bug", "release/merged", "needs-info", "triage", "stale", "ready", "review", "wip", "waiting"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
