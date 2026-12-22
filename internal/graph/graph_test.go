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

// A rule waiting for the end of a workflow's run follows the rule that starts
// it. A job that starts it but does nothing to an issue is no rule, so the
// rules that need it raise the run's end in its place, and with no such rule,
// the rules the workflow starts with.
func TestStartingAWorkflowLeadsToTheRuleWaitingForIt(t *testing.T) {
	const act = `
    runs-on: ubuntu-latest
    steps:
      - run: |
          # livw: Marks it.
          gh issue edit "$N" --add-label %s
`
	waiting, problems := workflow.Parse("verified.yml", []byte(`on:
  workflow_run:
    workflows: [Release]
    types: [completed]
jobs:
  verified:`+fmt.Sprintf(act, "verified")))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	start := "      - run: gh workflow run Release\n"
	for name, src := range map[string]string{
		"needs": "on: workflow_dispatch\njobs:\n  tag:\n    runs-on: ubuntu-latest\n    steps:\n" + start +
			"  staging:\n    needs: tag" + fmt.Sprintf(act, "staging") + "  other:" + fmt.Sprintf(act, "other"),
		"itself": "on: workflow_dispatch\njobs:\n  staging:" + fmt.Sprintf(act, "staging") + start +
			"  other:" + fmt.Sprintf(act, "other"),
		"apart": "on: workflow_dispatch\njobs:\n  tag:\n    runs-on: ubuntu-latest\n    steps:\n" + start +
			"  staging:" + fmt.Sprintf(act, "staging") + "  then:\n    needs: staging" + fmt.Sprintf(act, "then"),
	} {
		w, problems := workflow.Parse("tag.yml", []byte(src))
		if len(problems) > 0 {
			t.Fatal(problems)
		}
		g := Build([]*workflow.Workflow{w, waiting}, config.Kinds{})
		var by []string
		for _, l := range g.Before(g.Nodes[len(g.Nodes)-1].In[0], g.Nodes[len(g.Nodes)-1]) {
			by = append(by, l.Node.Key)
			if l.Starts != StartsYes {
				t.Errorf("%s: %s may not start it", name, l.Node.Key)
			}
		}
		if !slices.Equal(by, []string{"tag.staging"}) {
			t.Errorf("%s: led to by %v", name, by)
		}
	}
}

// The API that dispatches a workflow by its file leads where gh workflow run
// does: to the rule waiting for that run's end.
func TestDispatchingByTheAPILeadsWhereGhWorkflowRunDoes(t *testing.T) {
	const act = "    runs-on: ubuntu-latest\n    steps:\n      - run: |\n          # livw: Marks it.\n          gh issue edit \"$N\" --add-label %s\n"
	waiting, problems := workflow.Parse("verified.yml", []byte("on:\n  workflow_run:\n    workflows: [release.yml]\n    types: [completed]\njobs:\n  verified:\n"+fmt.Sprintf(act, "verified")))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	for _, start := range []string{
		"gh workflow run release.yml",
		"gh api -X POST repos/{owner}/{repo}/actions/workflows/release.yml/dispatches -f ref=main",
	} {
		src := "on: workflow_dispatch\njobs:\n  tag:\n    runs-on: ubuntu-latest\n    steps:\n      - run: " + start + "\n" +
			"  staging:\n    needs: tag\n" + fmt.Sprintf(act, "staging")
		w, problems := workflow.Parse("tag.yml", []byte(src))
		if len(problems) > 0 {
			t.Fatal(problems)
		}
		g := Build([]*workflow.Workflow{w, waiting}, config.Kinds{})
		var by []string
		for _, l := range g.Before(g.Nodes[len(g.Nodes)-1].In[0], g.Nodes[len(g.Nodes)-1]) {
			by = append(by, l.Node.Key+":"+string(l.Starts))
		}
		if !slices.Equal(by, []string{"tag.staging:yes"}) {
			t.Errorf("%s: led to by %v", start, by)
		}
	}
}

// A repository_dispatch leads to each rule that starts on its name, or on
// every name, even when GITHUB_TOKEN raises it. One whose name is known only
// at run time, or sent to another repository, leads nowhere.
func TestRepositoryDispatchLeadsToTheRulesOfItsName(t *testing.T) {
	const act = "    runs-on: ubuntu-latest\n    steps:\n      - run: |\n          # livw: Marks it.\n          gh issue edit \"$N\" --add-label %s\n"
	var rules []*workflow.Workflow
	for name, on := range map[string]string{
		"deploy":   "repository_dispatch:\n    types: [deploy]",
		"rollback": "repository_dispatch:\n    types: [rollback]",
		"any":      "repository_dispatch",
	} {
		w, problems := workflow.Parse(name+".yml", []byte("on:\n  "+on+"\njobs:\n  j:\n"+fmt.Sprintf(act, name)))
		if len(problems) > 0 {
			t.Fatal(problems)
		}
		rules = append(rules, w)
	}
	for call, want := range map[string][]string{
		"gh api repos/{owner}/{repo}/dispatches -f event_type=deploy":    {"any.j", "deploy.j"},
		"gh api repos/{owner}/{repo}/dispatches -f event_type=release":   {"any.j"},
		"gh api repos/{owner}/{repo}/dispatches -f event_type=\"$TYPE\"": nil,
		"gh api repos/acme/other/dispatches -f event_type=deploy":        nil,
	} {
		src := "on:\n  issues:\n    types: [opened]\njobs:\n  send:\n    runs-on: ubuntu-latest\n    steps:\n" +
			"      - run: |\n          # livw: Marks it.\n          gh issue edit \"$N\" --add-label sent\n          " + call + "\n" +
			"        env:\n          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}\n"
		w, problems := workflow.Parse("send.yml", []byte(src))
		if len(problems) > 0 {
			t.Fatal(problems)
		}
		g := Build(append([]*workflow.Workflow{w}, rules...), config.Kinds{})
		var got []string
		for _, e := range g.Nodes[0].Out {
			for _, l := range g.Next(e) {
				if l.Starts != StartsYes {
					t.Errorf("%s: %s may not start", call, l.Node.Key)
				}
				got = append(got, l.Node.Key)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s: leads to %v, want %v", call, got, want)
		}
	}
}

// starts lists what a one-rule workflow starts on.
func starts(t *testing.T, on, cond string) []string {
	t.Helper()
	src := "on:\n  " + on + "\njobs:\n  j:\n"
	if cond != "" {
		src += "    if: " + cond + "\n"
	}
	src += "    steps:\n      - run: |\n          # livw: Marks it.\n          gh issue edit \"$N\" --add-label x\n"
	w, problems := workflow.Parse("w.yml", []byte(src))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	g := Build([]*workflow.Workflow{w}, config.Kinds{})
	var out []string
	for _, n := range g.Nodes {
		for _, p := range n.In {
			out = append(out, p.ID())
		}
	}
	return out
}

// Each event starts a rule on each of its types, as on: names them or GitHub
// starts it by default. An event with no types starts it alone, and a
// dispatch starts it on each name its sender gives.
func TestStartsOnEachType(t *testing.T) {
	for on, want := range map[string][]string{
		"release:\n    types: [published, prereleased]": {"release.published", "release.prereleased"},
		"release":                             {"release.*"},
		"discussion:\n    types: [answered]":  {"discussion.answered"},
		"pull_request":                        {"pull_request.opened", "pull_request.synchronize", "pull_request.reopened"},
		"pull_request_target":                 {"pull_request.opened", "pull_request.synchronize", "pull_request.reopened"},
		"pull_request:\n    types: [labeled]": {"pull_request.labeled"},
		"check_run":                           {"check_run.*"},
		"status":                              {"status"},
		"push":                                {"push"},
		"schedule:\n    - cron: '0 0 * * *'":  {"schedule"},
		"workflow_dispatch":                   {"workflow_dispatch"},
		"repository_dispatch:\n    types: [deploy]": {"repository_dispatch:deploy"},
		"repository_dispatch":                       {"repository_dispatch"},
	} {
		if got := starts(t, on, ""); !slices.Equal(got, want) {
			t.Errorf("%q: starts on %v, want %v", on, got, want)
		}
	}
}

// pull_request_target is the pull request's own activity: its merge is the
// one a rule on pull_request sees, while the rule still knows which event it
// started on.
func TestPullRequestTargetIsThePullRequest(t *testing.T) {
	const merged = "github.event.pull_request.merged == true"
	a := starts(t, "pull_request_target:\n    types: [closed]", merged)
	b := starts(t, "pull_request:\n    types: [closed]", merged)
	if !slices.Equal(a, b) || !slices.Equal(a, []string{"pull_request.closed#merged"}) {
		t.Errorf("target starts on %v, pull_request on %v", a, b)
	}
	if got := starts(t, "pull_request_target:\n    types: [closed]", "github.event_name == 'pull_request_target'"); len(got) != 1 {
		t.Errorf("a rule on pull_request_target does not start on it: %v", got)
	}
	if got := starts(t, "pull_request_target:\n    types: [closed]", "github.event_name == 'pull_request'"); len(got) != 0 {
		t.Errorf("a rule on pull_request_target starts on pull_request: %v", got)
	}
	if got := starts(t, "repository_dispatch:\n    types: [deploy, rollback]", "github.event.action == 'deploy'"); !slices.Equal(got, []string{"repository_dispatch:deploy"}) {
		t.Errorf("a dispatch's action is its name: %v", got)
	}
}
