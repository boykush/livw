package builder

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/boykush/livw/internal/config"
	"github.com/boykush/livw/internal/graph"
	"github.com/boykush/livw/internal/workflow"
)

func example(t *testing.T, lang string) *graph.Graph {
	t.Helper()
	root := filepath.Join("..", "..", "examples", lang)
	cfg, err := config.Load(filepath.Join(root, config.File))
	if err != nil {
		t.Fatal(err)
	}
	flows, problems, err := workflow.Load(root)
	if err != nil || len(problems) > 0 {
		t.Fatal(err, problems)
	}
	return graph.Build(flows, cfg.Kinds)
}

func node(t *testing.T, g *graph.Graph, key string) *graph.Node {
	t.Helper()
	i := slices.IndexFunc(g.Nodes, func(n *graph.Node) bool { return n.Flow.Key == key })
	if i < 0 {
		t.Fatalf("no %s", key)
	}
	return g.Nodes[i]
}

// The demo tells one story in two languages, so only its words may differ.
func TestExamplesMatch(t *testing.T) {
	en, ja := example(t, "en"), example(t, "ja")
	if len(en.Nodes) != len(ja.Nodes) {
		t.Fatalf("%d and %d workflows", len(en.Nodes), len(ja.Nodes))
	}
	for i, n := range en.Nodes {
		m := ja.Nodes[i]
		if n.Flow.Key != m.Flow.Key || !reflect.DeepEqual(n.In, m.In) || !reflect.DeepEqual(n.From, m.From) || !reflect.DeepEqual(n.Out, m.Out) {
			t.Errorf("%s differs", n.Flow.Key)
		}
	}
}

func TestLifecycleOfOneKind(t *testing.T) {
	g := example(t, "en")
	ask, decide := node(t, g, "check-bug-reports"), node(t, g, "decide-on-features")
	if !slices.Contains(ask.Kinds, "label:bug") || slices.Contains(ask.Kinds, "label:feature") {
		t.Errorf("bug rule applies to %v", ask.Kinds)
	}
	if slices.Contains(decide.Kinds, "label:bug") {
		t.Errorf("feature rule applies to %v", decide.Kinds)
	}
	if len(ask.In) != 1 || ask.In[0].ID() != "issues.labeled:triage" {
		t.Errorf("starts on %v", ask.In)
	}
}

func TestEventsConnectWorkflows(t *testing.T) {
	g := example(t, "en")
	triage := node(t, g, "triage-new-issues")
	var next []string
	for _, l := range g.Next(triage.Out[0]) {
		next = append(next, l.Node.Flow.Key+" "+string(l.Starts))
	}
	if want := []string{"check-bug-reports yes", "decide-on-features yes"}; !slices.Equal(next, want) {
		t.Errorf("got %v, want %v", next, want)
	}
	// GITHUB_TOKEN raises the event, and no workflow starts on it.
	for _, l := range g.Next(node(t, g, "document-features").Out[0]) {
		if l.Starts != graph.StartsNo {
			t.Errorf("%s starts: %s", l.Node.Flow.Key, l.Starts)
		}
	}
	if from := node(t, g, "resume-on-reply").From; len(from) != 1 || from[0].Arg != "needs-info" {
		t.Errorf("picks up from %v", from)
	}
}

func TestBuild(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	dir := filepath.Join(root, workflow.Dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(src string) {
		if err := os.WriteFile(filepath.Join(dir, "a.yml"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const src = "name: </script><b>x\non: issues\njobs:\n  a:\n    steps:\n      - run: |\n          # livw: gh issue pin\n          gh issue pin 1\n"
	write(src)
	b := &Builder{Root: root, OutDir: out}
	if err := b.Build(); err != nil {
		t.Fatal(err)
	}
	for _, page := range []string{"index.html", "rule/a.html"} {
		html, err := os.ReadFile(filepath.Join(out, page))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(html), "</script><b>") {
			t.Errorf("%s carries a workflow's name as markup", page)
		}
	}
	write(strings.Replace(src, "livw: gh issue pin", "livw: pin it", 1))
	if err := b.Build(); err == nil || !strings.Contains(err.Error(), "a.yml:7") {
		t.Errorf("an unreadable annotation built: %v", err)
	}
}
