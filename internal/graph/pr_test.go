package graph

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/boykush/livw/internal/config"
	"github.com/boykush/livw/internal/workflow"
)

// rule is a workflow of one rule, by what it starts on and what it tests.
type rule struct{ on, cond string }

// leads gives the rules that what a sender's call raises starts, each with
// how it starts. token is the sender's GH_TOKEN.
func leads(t *testing.T, call, token string, rules map[string]rule) map[string]Starts {
	t.Helper()
	src := "on: workflow_dispatch\njobs:\n  send:\n    runs-on: ubuntu-latest\n    steps:\n" +
		"      - env:\n          GH_TOKEN: " + token + "\n        run: |\n          # livw: Does it.\n          " + call + "\n"
	sender, problems := workflow.Parse("send.yml", []byte(src))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	flows := []*workflow.Workflow{sender}
	for name, r := range rules {
		src := "on:\n  " + r.on + "\njobs:\n  j:\n"
		if r.cond != "" {
			src += "    if: ${{ " + r.cond + " }}\n"
		}
		src += "    runs-on: ubuntu-latest\n    steps:\n      - run: |\n          # livw: Says so.\n          gh pr comment \"$N\" --body ok\n"
		w, problems := workflow.Parse(name+".yml", []byte(src))
		if len(problems) > 0 {
			t.Fatal(name, problems)
		}
		flows = append(flows, w)
	}
	workflow.ReadMerges(flows, "main")
	g := Build(flows, config.Kinds{Labels: []string{"bug"}})
	out := map[string]Starts{}
	for _, n := range g.Nodes {
		if n.Key != "send.send" {
			continue
		}
		for _, e := range n.Out {
			for _, l := range g.Next(e) {
				if l.Node != n {
					out[strings.TrimSuffix(l.Node.Key, ".j")] = l.Starts
				}
			}
		}
	}
	return out
}

func names(m map[string]Starts) []string {
	var out []string
	for k, v := range m {
		out = append(out, k+":"+string(v))
	}
	slices.Sort(out)
	return out
}

const app = "${{ steps.app.outputs.token }}"

// A rule that opens a pull request leads to the rules that start on its
// opening, whether they name the type or start on pull_request's defaults.
func TestOpeningAPullRequestLeadsToTheRulesOnIt(t *testing.T) {
	got := leads(t, "gh pr create --fill --label ready", app, map[string]rule{
		"opened":   {on: "pull_request:\n    types: [opened]"},
		"default":  {on: "pull_request"},
		"labeled":  {on: "pull_request:\n    types: [labeled]", cond: "github.event.label.name == 'ready'"},
		"other":    {on: "pull_request:\n    types: [labeled]", cond: "github.event.label.name == 'other'"},
		"closed":   {on: "pull_request:\n    types: [closed]"},
		"issues":   {on: "issues:\n    types: [opened, labeled]"},
		"comments": {on: "issue_comment:\n    types: [created]"},
	})
	if want := []string{"default:yes", "labeled:yes", "opened:yes"}; !slices.Equal(names(got), want) {
		t.Errorf("leads to %v, want %v", names(got), want)
	}
}

// A merge leads to the rules that test for one, to those on the push of the
// merge, and to those on any closing. A closing without one leads only to the
// last, and auto-merge to none of them: it only arms the merge.
func TestMergeIsNotClosing(t *testing.T) {
	rules := map[string]rule{
		"merged":   {on: "pull_request:\n    types: [closed]", cond: "github.event.pull_request.merged == true"},
		"unmerged": {on: "pull_request:\n    types: [closed]", cond: "github.event.pull_request.merged == false"},
		"target":   {on: "pull_request_target:\n    types: [closed]", cond: "github.event.pull_request.merged"},
		"push":     {on: "push:\n    branches: [main]"},
		"any":      {on: "pull_request:\n    types: [closed]"},
		"auto":     {on: "pull_request:\n    types: [auto_merge_enabled]"},
	}
	for call, want := range map[string][]string{
		"gh pr merge 1 --squash":                                       {"any:yes", "merged:yes", "push:yes", "target:yes"},
		"gh api -X PUT repos/{owner}/{repo}/pulls/1/merge":             {"any:yes", "merged:yes", "push:yes", "target:yes"},
		"gh pr close 1":                                                {"any:yes", "unmerged:yes"},
		"gh api -X PATCH repos/{owner}/{repo}/pulls/1 -f state=closed": {"any:yes", "unmerged:yes"},
		"gh pr merge 1 --auto --squash":                                {"auto:yes"},
	} {
		if got := names(leads(t, call, app, rules)); !slices.Equal(got, want) {
			t.Errorf("%s: leads to %v, want %v", call, got, want)
		}
	}
}

// A pull request's label is a state of its own: it starts the rules on a
// pull request's labeling, never those on an issue's, and the other way round.
func TestPullRequestLabelsAreNotIssueLabels(t *testing.T) {
	rules := map[string]rule{
		"pr":    {on: "pull_request:\n    types: [labeled]", cond: "github.event.label.name == 'ready'"},
		"issue": {on: "issues:\n    types: [labeled]", cond: "github.event.label.name == 'ready'"},
	}
	for call, want := range map[string][]string{
		"gh pr edit 1 --add-label ready":    {"pr:yes"},
		"gh issue edit 1 --add-label ready": {"issue:yes"},
	} {
		if got := names(leads(t, call, app, rules)); !slices.Equal(got, want) {
			t.Errorf("%s: leads to %v, want %v", call, got, want)
		}
	}
	// A pull request listed by its label, or one the rule asks to carry it, is
	// picked up from the pull request's label, not the issue's.
	for _, cond := range []string{"", "contains(github.event.pull_request.labels.*.name, 'ready')"} {
		src := "on:\n  pull_request:\n    types: [synchronize]\njobs:\n  j:\n"
		call := "gh pr list --label ready\n          # livw: Merges it.\n          gh pr merge 1"
		if cond != "" {
			src += "    if: " + cond + "\n"
			call = "gh pr merge 1"
		}
		src += "    runs-on: ubuntu-latest\n    steps:\n      - run: |\n          # livw: Does it.\n          " + call + "\n"
		w, problems := workflow.Parse("w.yml", []byte(src))
		if len(problems) > 0 {
			t.Fatal(problems)
		}
		g := Build([]*workflow.Workflow{w}, config.Kinds{})
		var from []string
		for _, p := range g.Nodes[0].From {
			from = append(from, p.ID())
		}
		if !slices.Equal(from, []string{"pull_request.labeled:ready"}) {
			t.Errorf("%q: from %v", cond, from)
		}
	}
}

// A comment on a pull request raises issue_comment as one on an issue does,
// and a rule that tests github.event.issue.pull_request tells them apart.
func TestCommentsOnPullRequestsAndIssues(t *testing.T) {
	rules := map[string]rule{
		"pr":    {on: "issue_comment:\n    types: [created]", cond: "github.event.issue.pull_request"},
		"issue": {on: "issue_comment:\n    types: [created]", cond: "!github.event.issue.pull_request"},
		"any":   {on: "issue_comment"},
	}
	for call, want := range map[string][]string{
		"gh pr comment 1 --body hi":    {"any:yes", "pr:yes"},
		"gh issue comment 1 --body hi": {"any:yes", "issue:yes"},
		"gh pr close 1 --comment bye":  {"any:yes", "pr:yes"},
	} {
		if got := names(leads(t, call, app, rules)); !slices.Equal(got, want) {
			t.Errorf("%s: leads to %v, want %v", call, got, want)
		}
	}
}

// GITHUB_TOKEN opening a pull request, pushing to it or reopening it makes a
// pull_request run that waits for approval. Any other activity, and
// pull_request_target, it starts nothing on; another token starts them all.
func TestGitHubTokenOnPullRequests(t *testing.T) {
	rules := map[string]rule{
		"opened":   {on: "pull_request:\n    types: [opened]"},
		"sync":     {on: "pull_request:\n    types: [synchronize]"},
		"reopened": {on: "pull_request:\n    types: [reopened]"},
		"target":   {on: "pull_request_target:\n    types: [opened]"},
		"labeled":  {on: "pull_request:\n    types: [labeled]"},
		"closed":   {on: "pull_request:\n    types: [closed]"},
	}
	const actions = "${{ github.token }}"
	for _, c := range []struct {
		call, token string
		want        []string
	}{
		{"gh pr create --fill --label x", actions, []string{"labeled:no", "opened:approval", "target:no"}},
		{"gh pr update-branch 1", actions, []string{"sync:approval"}},
		{"gh pr reopen 1", actions, []string{"reopened:approval"}},
		{"gh pr merge 1", actions, []string{"closed:no"}},
		{"gh pr create --fill --label x", app, []string{"labeled:yes", "opened:yes", "target:yes"}},
		{"gh pr reopen 1", "${{ secrets.GITHUB_TOKEN || secrets.PAT }}", []string{"reopened:unknown"}},
	} {
		if got := names(leads(t, c.call, c.token, rules)); !slices.Equal(got, c.want) {
			t.Errorf("%s with %s: leads to %v, want %v", c.call, c.token, got, c.want)
		}
	}
	// A rule on both events starts on pull_request's, once it is approved.
	both := map[string]rule{"both": {on: "pull_request:\n    types: [opened]\n  pull_request_target:\n    types: [opened]"}}
	if got := names(leads(t, "gh pr create --fill", actions, both)); !slices.Equal(got, []string{"both:approval"}) {
		t.Errorf("leads to %v", got)
	}
}

// A job that only changes pull requests is a rule all the same, and one the
// pull request's rules follow.
func TestARuleThatOnlyChangesPullRequests(t *testing.T) {
	w, problems := workflow.Parse("w.yml", []byte(fmt.Sprintf("on:\n  issues:\n    types: [labeled]\njobs:\n  j:\n    runs-on: ubuntu-latest\n    steps:\n      - run: |\n          # livw: Opens it.\n          %s\n", "gh pr create --fill")))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	g := Build([]*workflow.Workflow{w}, config.Kinds{})
	if len(g.Nodes) != 1 || len(g.Nodes[0].Out) != 1 || g.Nodes[0].Out[0].ID() != "pull_request.opened" {
		t.Errorf("got %+v", g.Nodes)
	}
}
