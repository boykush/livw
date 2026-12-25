package graph

import (
	"slices"
	"testing"

	"github.com/boykush/livw/internal/config"
	"github.com/boykush/livw/internal/workflow"
)

func TestAgenticRulesJoinTheOthers(t *testing.T) {
	parse := func(file, text string) *workflow.Workflow {
		w, problems := workflow.Parse(file, []byte(text))
		if w == nil {
			t.Fatal(problems)
		}
		return w
	}
	g := Build([]*workflow.Workflow{
		parse("hand.yml", "on: issues\njobs:\n  over:\n    steps:\n      - env: {GH_TOKEN: x}\n        run: gh issue edit 1 --add-label implementer/agent\n  other:\n    steps:\n      - env: {GH_TOKEN: x}\n        run: gh issue edit 1 --add-label bug\n"),
		parse("aw.md", `---
on:
  issues:
    types: [opened, labeled]
    names: implementer/agent
  roles: [admin]
if: github.event.sender.login == github.repository_owner
jobs:
  fallback:
    needs: safe_outputs
    if: always()
    steps:
      - run: gh issue comment 1
safe-outputs:
  create-pull-request:
    github-token: ${{ steps.writer.outputs.token }}
  add-labels:
    allowed: [team-*]
---
`),
		parse("review.yml", "on:\n  pull_request:\n    types: [opened]\njobs:\n  r:\n    steps:\n      - run: gh pr comment 1\n"),
	}, config.Kinds{})
	at := func(key string) *Node {
		i := slices.IndexFunc(g.Nodes, func(n *Node) bool { return n.Key == key })
		if i < 0 {
			t.Fatalf("no %s", key)
		}
		return g.Nodes[i]
	}
	var in []string
	for _, p := range at("aw.agent").In {
		in = append(in, p.ID())
	}
	slices.Sort(in)
	if !slices.Equal(in, []string{"issues.labeled:implementer/agent", "issues.opened"}) {
		t.Errorf("names: narrows labeled alone, got %v", in)
	}
	leads := func(from, to string) (Starts, bool) {
		for _, e := range at(from).Out {
			for _, l := range g.Next(e) {
				if l.Node.Key == to {
					return l.Starts, true
				}
			}
		}
		return "", false
	}
	if how, ok := leads("hand.over", "aw.agent"); !ok || how != StartsYes {
		t.Errorf("the label leads to the agent: %v %v", how, ok)
	}
	if _, ok := leads("hand.other", "aw.agent"); ok {
		t.Error("another label does not")
	}
	if how, ok := leads("aw.agent", "review.r"); !ok || how != StartsYes {
		t.Errorf("the agent's pull request leads to its review: %v %v", how, ok)
	}
	if after := at("aw.fallback").After; len(after) != 1 || after[0].Key != "aw.agent" {
		t.Errorf("the fallback comes after the agent once, got %d", len(after))
	}
	for _, u := range Labels([]*workflow.Workflow{at("aw.agent").Flow}) {
		if u.Label != "implementer/agent" {
			t.Errorf("a pattern is no label: %q", u.Label)
		}
	}
}
