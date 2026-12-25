package catalog

import (
	"slices"
	"testing"
)

func TestSafeOutput(t *testing.T) {
	for _, c := range []struct {
		name     string
		settings map[string][]string
		pr       bool
		want     []Effect
	}{
		{"add-labels", map[string][]string{"allowed": {"ready", "team-*"}, "max": {"3"}}, false, []Effect{{Kind: Label, Arg: "ready"}, {Kind: Label, Arg: "team-*", Pattern: true}}},
		{"add-labels", nil, true, []Effect{{Kind: PRLabel}}},
		{"create-issue", map[string][]string{"labels": {"bug"}, "assignees": {"me"}}, true, []Effect{{Kind: Open}, {Kind: Label, Arg: "bug"}, {Kind: Assign, Arg: "me"}}},
		{"update-issue", map[string][]string{"status": {""}}, false, []Effect{{Kind: Edit}, {Kind: Close}, {Kind: Reopen}}},
		{"update-issue", map[string][]string{"title": {""}}, false, []Effect{{Kind: Edit}}},
		{"assign-to-agent", nil, false, []Effect{{Kind: Assign, Arg: "copilot"}}},
		{"create-pull-request", map[string][]string{"labels": {"ai"}, "team-reviewers": {"core"}}, false, []Effect{{Kind: PROpen}, {Kind: PRLabel, Arg: "ai"}, {Kind: PRRequest, Arg: "core"}}},
		{"add-reviewer", map[string][]string{"allowed-reviewers": {"a"}, "allowed-team-reviewers": {"b"}}, false, []Effect{{Kind: PRRequest, Arg: "a"}, {Kind: PRRequest, Arg: "b"}}},
	} {
		op, ok := SafeOutput(c.name, c.settings, c.pr)
		if !ok || !slices.Equal(op.Effects, c.want) {
			t.Errorf("%s %v: got %v", c.name, c.settings, op.Effects)
		}
	}
	op, _ := SafeOutput("update-project", map[string][]string{"project": {"https://github.com/orgs/acme/projects/42"}}, false)
	if op.Owner != "acme" || op.Arg(Project) != "42" {
		t.Errorf("got owner %q, project %q", op.Owner, op.Arg(Project))
	}
	for _, name := range []string{"noop", "threat-detection", "create-discussion", "something-new"} {
		if _, ok := SafeOutput(name, nil, false); ok {
			t.Errorf("%s is no business of livw's", name)
		}
	}
	if !(Effect{Kind: Label, Arg: "team-*", Pattern: true}).Dynamic() || (Effect{Kind: Label, Arg: "a*b"}).Dynamic() {
		t.Error("only a pattern is known when the workflow runs")
	}
}
