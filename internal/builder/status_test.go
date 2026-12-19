package builder

import (
	"slices"
	"testing"

	"github.com/boykush/livw/internal/config"
	"github.com/boykush/livw/internal/graph"
	"github.com/boykush/livw/internal/workflow"
)

func moves(v statusView) []string {
	var out []string
	for _, m := range v.Moves {
		out = append(out, v.States[m.From]+" > "+v.States[m.To]+" "+m.Rule)
	}
	return out
}

// The examples declare both lists, so the two pictures differ.
func TestStatusOfTheExamples(t *testing.T) {
	cfg, err := config.Load("../../examples/en/livw.yaml")
	if err != nil {
		t.Fatal(err)
	}
	r := &renderer{cfg: cfg, graph: example(t, "en")}
	views := r.statuses()
	if len(views) != 2 {
		t.Fatalf("%d lists", len(views))
	}
	for i, want := range [][]string{
		{"Todo > In review check-bug-reports.ask", "Todo > In review decide-on-features.ask", "In review > Todo resume-on-reply.resume"},
		{"Triage > Waiting on reporter check-bug-reports.ask", "Triage > Ready check-bug-reports.accept", "Triage > Deciding decide-on-features.ask", "Waiting on reporter > Ready resume-on-reply.resume"},
	} {
		if got := moves(views[i]); !slices.Equal(got, want) {
			t.Errorf("%s: %v", views[i].Name, got)
		}
		// Each adds a fact to an issue whose facts there is no reading.
		if want := []string{"triage-new-issues.triage", "start-work.start", "accept-features.accept"}; !slices.Equal(views[i].Unknown, want) {
			t.Errorf("%s unknown: %v", views[i].Name, views[i].Unknown)
		}
	}
}

// A label any of which lets the rule run is one state it may start from, and a
// rule that touches no declared fact is no line and nothing unknown.
func TestStatusFromEitherLabel(t *testing.T) {
	const src = `name: Pick
on:
  issues:
    types: [assigned, closed]
jobs:
  pick:
    name: When assigned, take it
    if: github.event.action == 'assigned' && (contains(github.event.issue.labels.*.name, 'ready') || contains(github.event.issue.labels.*.name, 'blocked'))
    steps:
      - run: |
          # livw: Taken.
          gh issue edit "$N" --add-label doing --remove-label ready --remove-label blocked
  note:
    name: When closed, thank them
    if: github.event.action == 'closed'
    steps:
      - run: |
          # livw: Thanks.
          gh issue edit "$N" --add-label thanked
`
	w, problems := workflow.Parse("pick.yml", []byte(src))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	g := graph.Build([]*workflow.Workflow{w}, config.Kinds{})
	states := []config.State{{Name: "New"}, {Name: "Blocked", Facts: []string{"blocked"}}, {Name: "Ready", Facts: []string{"Ready"}}, {Name: "Doing", Facts: []string{"doing"}}}
	v := deriveStatus(g.InOrder(), states, func(p graph.Port) string { return p.Event })
	if want := []string{"Ready > Doing pick.pick", "Blocked > Doing pick.pick"}; !slices.Equal(moves(v), want) {
		t.Errorf("moves %v", moves(v))
	}
	if len(v.Unknown) > 0 {
		t.Errorf("unknown %v", v.Unknown)
	}
}
