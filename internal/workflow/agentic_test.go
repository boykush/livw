package workflow

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/boykush/livw/internal/catalog"
)

// implementer has the shape of this repository's own implement-aw.md.
const implementer = `---
# livw: enabled
# Hands an issue to an agent.
name: Implementer
on:
  issues:
    types: [labeled]
    names: [implementer/agent]
  roles: [admin]
  reaction: eyes
  status-comment: true
if: github.event.sender.login == github.repository_owner
engine:
  id: claude
jobs:
  ids:
    needs: activation
    runs-on: ubuntu-latest
    steps:
      - run: echo
  # Takes over.
  fallback:
    name: When the agent could not, another does
    needs: [activation, ids, agent, detection, safe_outputs]
    if: always() && needs.agent.result == 'failure'
    runs-on: ubuntu-latest
    steps:
      # livw[gh pr create]: Still gets it done.
      - uses: anthropics/claude-code-action@v1
  safe_outputs:
    pre-steps:
      - run: echo
safe-outputs:
  threat-detection:
    max-ai-credits: 100
  # Offers the change for review.
  create-pull-request:
    github-token: ${{ steps.writer.outputs.token }}
  add-comment:
    max: 1
  noop: false
---

# Instructions
`

func jobOf(t *testing.T, w *Workflow, id string) *Job {
	t.Helper()
	i := slices.IndexFunc(w.Jobs, func(j *Job) bool { return j.ID == id })
	if i < 0 {
		t.Fatalf("no job %s", id)
	}
	return w.Jobs[i]
}

func TestAgenticWorkflow(t *testing.T) {
	w, problems := Parse(".github/workflows/implement.md", []byte(implementer))
	if w == nil {
		t.Fatalf("not read: %v", problems)
	}
	if w.Name != "Implementer" || w.Purpose != "Hands an issue to an agent." {
		t.Errorf("got %q, %q", w.Name, w.Purpose)
	}
	if len(w.Triggers) != 1 || w.Triggers[0].Event != "issues" || !slices.Equal(w.Triggers[0].Types, []string{"labeled"}) {
		t.Errorf("settings under on: are no triggers: %+v", w.Triggers)
	}
	for _, j := range w.Jobs {
		if j.Agent != (j.ID == AgentJob) {
			t.Errorf("%s runs an agent: %v", j.ID, j.Agent)
		}
	}
	agent := jobOf(t, w, AgentJob)
	if agent.Name != "Implementer" || agent.If != "github.event.sender.login == github.repository_owner" {
		t.Errorf("agent %q if %q", agent.Name, agent.If)
	}
	if !slices.Equal(agent.Needs, []string{"activation", "ids"}) {
		t.Errorf("the agent needs %v", agent.Needs)
	}
	var labels []string
	for _, c := range agent.Conds {
		labels = append(labels, c.Compared("github.event.label.name")...)
	}
	if !slices.Equal(labels, []string{"implementer/agent"}) {
		t.Errorf("starts on %v", labels)
	}
	if len(agent.Steps) != 2 {
		t.Fatalf("one step for each token, got %d", len(agent.Steps))
	}
	for i, want := range []struct {
		raw   string
		kind  catalog.Kind
		token Token
		line  int
	}{
		{"safe-outputs.create-pull-request", catalog.PROpen, TokenOther, 37},
		{"safe-outputs.add-comment", catalog.Comment, TokenUnknown, 39},
	} {
		s := agent.Steps[i]
		a := s.Actions[0]
		if a.Raw != want.raw || a.Op.Effects[0].Kind != want.kind || s.Token != want.token || a.Line != want.line || !a.May {
			t.Errorf("got %s %v by %s at %d, may %v", a.Raw, a.Op.Effects, s.Token, a.Line, a.May)
		}
	}
	if len(problems) != 1 || problems[0].Line != 39 {
		t.Errorf("only add-comment says nothing of its purpose: %v", problems)
	}
	if got := jobOf(t, w, "fallback"); !slices.Equal(got.Needs, []string{"activation", "ids", AgentJob}) || got.Steps[0].Actions[0].May {
		t.Errorf("fallback needs %v, does %+v", got.Needs, got.Steps[0].Actions)
	}
	if len(w.Jobs) != 4 {
		t.Errorf("gh-aw's own jobs are none of the file's: %d jobs", len(w.Jobs))
	}
}

func TestAgenticDescriptionNamesTheRule(t *testing.T) {
	w, _ := Parse("a.md", []byte("---\nname: Agent\ndescription: >\n  When asked,\n  it answers\non: issues\n---\n"))
	if got := jobOf(t, w, AgentJob).Name; got != "When asked, it answers" {
		t.Errorf("got %q", got)
	}
}

func TestAgenticTokens(t *testing.T) {
	for frontmatter, want := range map[string]Token{
		"  add-comment:\n": TokenUnknown,
		"  github-token: ${{ secrets.GITHUB_TOKEN }}\n  add-comment:\n":                                             TokenActions,
		"  github-app:\n    client-id: x\n  add-comment:\n":                                                         TokenOther,
		"  github-token: ${{ secrets.PAT }}\n  add-comment:\n    max: 2\n":                                          TokenOther,
		"  github-token: ${{ secrets.PAT }}\n  add-comment:\n    github-token: ${{ secrets.GITHUB_TOKEN }}\n":       TokenActions,
		"  github-token: ${{ secrets.GITHUB_TOKEN }}\n  add-comment:\n    github-app:\n      client-id: x\n":        TokenOther,
		"  add-comment:\n    github-token: ${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}\n    max: 1\n": TokenUnknown,
	} {
		w, _ := Parse("a.md", []byte("---\non: issues\nsafe-outputs:\n"+frontmatter+"---\n"))
		if got := jobOf(t, w, AgentJob).Steps[0].Token; got != want {
			t.Errorf("%s: got %s, want %s", frontmatter, got, want)
		}
	}
}

func TestAgenticActsOnWhatStartsIt(t *testing.T) {
	for on, want := range map[string]catalog.Kind{
		"issues":                             catalog.Comment,
		"schedule":                           catalog.Comment,
		"pull_request":                       catalog.PRComment,
		"[pull_request, issues]":             catalog.Comment,
		"{pull_request: {}, roles: [admin]}": catalog.PRComment,
	} {
		w, _ := Parse("a.md", []byte("---\non: "+on+"\nsafe-outputs:\n  add-comment:\n---\n"))
		if got := jobOf(t, w, AgentJob).Steps[0].Actions[0].Op.Effects[0].Kind; got != want {
			t.Errorf("on %s: got %s, want %s", on, got, want)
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
		"agent.md":       implementer,
		"agent.lock.yml": "# livw: enabled\nname: Implementer\non: issues\njobs:\n  x:\n    runs-on: ubuntu-latest\n",
		// Its source is not beside it, so it is a workflow like any other.
		"alone.lock.yml": "# livw: enabled\nname: Alone\non: issues\njobs:\n  x:\n    runs-on: ubuntu-latest\n",
		"start.yml":      "# livw: enabled\non: issues\njobs:\n  x:\n    steps:\n      - run: gh workflow run agent.lock.yml\n",
		"off.md":         "---\non: [\nsafe-outputs:\n---\n",
		"README.md":      "# Workflows\n",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	flows, problems, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	var read []string
	for _, w := range flows {
		read = append(read, filepath.Base(w.File))
	}
	if !slices.Equal(read, []string{"agent.md", "alone.lock.yml", "start.yml"}) {
		t.Errorf("read %v", read)
	}
	if len(problems) != 1 || filepath.Base(problems[0].File) != "agent.md" {
		t.Errorf("Markdown that is not marked is left alone: %v", problems)
	}
	if got := flows[2].Jobs[0].Dispatches()[0].Workflow; got != "Implementer" {
		t.Errorf("a compiled workflow is started by the name of its source, got %q", got)
	}
}
