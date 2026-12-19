package workflow

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/boykush/livw/internal/catalog"
)

const agenticSample = `---
# livw: enabled
# Why the agent is here.
name: Agent
description: When an issue needs a decision, an agent may accept it
on:
  issues:
    types: [labeled]
    names: [needs-decision]
if: contains(github.event.issue.labels.*.name, 'feature')
safe-outputs:
  # Says why.
  add-comment:
  # Accepts it.
  add-labels:
    allowed: [accepted, area-*]
  update-project:
    project: https://github.com/orgs/o/projects/1
    github-token: ${{ secrets.PROJECTS_PAT }}
  create-pull-request:
  noop:
---

# Instructions

Read the issue.
`

func TestAgenticWorkflow(t *testing.T) {
	w, problems := Parse(".github/workflows/agent.md", []byte(agenticSample))
	if w == nil {
		t.Fatalf("not read: %v", problems)
	}
	if w.Name != "Agent" || w.Purpose != "Why the agent is here." || len(w.Jobs) != 1 {
		t.Fatalf("got %q, %q, %d jobs", w.Name, w.Purpose, len(w.Jobs))
	}
	j := w.Jobs[0]
	if j.ID != AgentJob || j.Name != "When an issue needs a decision, an agent may accept it" {
		t.Errorf("job %q %q", j.ID, j.Name)
	}
	if len(w.Triggers) != 1 || w.Triggers[0].Event != "issues" || !slices.Equal(w.Triggers[0].Types, []string{"labeled"}) {
		t.Errorf("triggers %+v", w.Triggers)
	}
	// names: joins if: in the job's own condition.
	if len(j.Conds) != 1 || !slices.Equal(j.Conds[0].Compared("github.event.label.name"), []string{"needs-decision"}) ||
		!slices.Equal(j.Conds[0].Asked("github.event.issue.labels.*.name"), []string{"feature"}) {
		t.Errorf("conds %v", j.Conds)
	}
	if len(j.Steps) != 2 {
		t.Fatalf("one step for each token, got %d", len(j.Steps))
	}
	if j.Steps[0].Token != TokenUnknown || j.Steps[1].Token != TokenOther {
		t.Errorf("tokens %s %s", j.Steps[0].Token, j.Steps[1].Token)
	}
	var raws []string
	for _, s := range j.Steps {
		for _, a := range s.Actions {
			raws = append(raws, a.Raw)
			if !a.May || a.Op.Surface != catalog.Agentic {
				t.Errorf("%s: may %v, surface %s", a.Raw, a.May, a.Op.Surface)
			}
		}
	}
	if !slices.Equal(raws, []string{"safe-outputs.add-comment", "safe-outputs.add-labels", "safe-outputs.update-project"}) {
		t.Errorf("actions %v", raws)
	}
	labels := j.Steps[0].Actions[1]
	if want := []catalog.Effect{{Kind: catalog.Label, Arg: "accepted"}, {Kind: catalog.Label, Arg: "area-*"}}; !slices.Equal(labels.Op.Effects, want) {
		t.Errorf("effects %v", labels.Op.Effects)
	}
	if labels.Line != 15 {
		t.Errorf("line %d", labels.Line)
	}
	if len(problems) != 1 || problems[0].Line != 17 {
		t.Errorf("only update-project says nothing of its purpose: %v", problems)
	}
}

func TestAgenticTokens(t *testing.T) {
	for frontmatter, want := range map[string]Token{
		"safe-outputs:\n  add-comment:\n":                                                 TokenUnknown,
		"safe-outputs:\n  github-token: ${{ secrets.GITHUB_TOKEN }}\n  add-comment:\n":    TokenActions,
		"safe-outputs:\n  github-app:\n    client-id: x\n  add-comment:\n":                TokenOther,
		"safe-outputs:\n  add-comment:\n    github-token: ${{ secrets.PAT }}\n":           TokenOther,
		"safe-outputs:\n  github-token: ${{ secrets.PAT }}\n  add-comment:\n    max: 2\n": TokenOther,
	} {
		w, _ := Parse("a.md", []byte("---\non: issues\n"+frontmatter+"---\n"))
		if got := w.Jobs[0].Steps[0].Token; got != want {
			t.Errorf("%s: got %s, want %s", frontmatter, got, want)
		}
	}
}

func TestLoadReadsAgenticSourcesNotTheirLocks(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, Dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"agent.md":       agenticSample,
		"agent.lock.yml": "# livw: enabled\nname: Agent\non: issues\njobs:\n  x:\n    runs-on: ubuntu-latest\n",
		"off.md":         "---\non: issues\nsafe-outputs:\n  add-comment:\n---\n",
		"README.md":      "# Workflows\n",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	flows, _, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(flows) != 1 || flows[0].File != ".github/workflows/agent.md" {
		t.Errorf("got %d flows", len(flows))
	}
}
