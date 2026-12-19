package builder

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/boykush/livw/internal/config"
	"github.com/boykush/livw/internal/expr"
	"github.com/boykush/livw/internal/graph"
	"github.com/boykush/livw/internal/i18n"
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

func TestWorkflowsInTheOrderAnIssueMeetsThem(t *testing.T) {
	g := example(t, "en")
	var got []string
	for _, n := range g.InOrder() {
		got = append(got, n.Flow.Key)
	}
	if len(got) != len(g.Nodes) || got[0] != "triage-new-issues" || got[1] != "check-bug-reports" {
		t.Errorf("got %v", got)
	}
}

func TestPictureOfOneWorkflow(t *testing.T) {
	g := example(t, "en")
	r := &renderer{cfg: config.Config{Lang: "en"}, graph: g}
	lines := func(key string) []string {
		var out []string
		for _, l := range r.picture(node(t, g, key)).Lines {
			out = append(out, l.From+" > "+l.To+" "+l.How)
		}
		slices.Sort(out)
		return out
	}
	for key, want := range map[string][]string{
		"document-features": {
			"before close-silent-issues > state issues.closed yes",
			"job document > state issues.opened yes",
			"state issues.closed > job document yes",
			"state issues.opened > next triage-new-issues no",
		},
		// Each branch leads only to where that branch leaves the issue.
		"check-bug-reports": {
			"before triage-new-issues > state issues.labeled:triage yes",
			"job accept > state issues.labeled:ready yes",
			"job ask > state issue_comment.created yes",
			"job ask > state issues.labeled:needs-info yes",
			"state issue_comment.created > next resume-on-reply no",
			"state issues.labeled:needs-info > next close-silent-issues from",
			"state issues.labeled:needs-info > next resume-on-reply from",
			"state issues.labeled:ready > next start-work from",
			"state issues.labeled:triage > job accept yes",
			"state issues.labeled:triage > job ask yes",
		},
	} {
		if got := lines(key); !slices.Equal(got, want) {
			t.Errorf("%s:\n%s", key, strings.Join(got, "\n"))
		}
	}
}

func TestFacetsAreClosedSets(t *testing.T) {
	r := &renderer{cfg: config.Config{Lang: "en"}, graph: example(t, "en")}
	facets, values := r.facets()
	var names []string
	for _, x := range facets {
		names = append(names, x.Name)
	}
	// A label an `if:` asks for could be any string, so it is no filter.
	if want := []string{"trigger"}; !slices.Equal(names, want) {
		t.Errorf("offers %v, want %v", names, want)
	}
	v := values[node(t, r.graph, "decide-on-features")]
	if want := []string{"issues.labeled"}; !slices.Equal(v["trigger"], want) || len(v) != 1 {
		t.Errorf("a workflow that starts on a label matches %v", v)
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
	const src = "name: </script><b>x\non: issues\njobs:\n  a:\n    steps:\n      - run: |\n          # livw: Seen first.\n          gh issue pin 1\n"
	write(src)
	b := &Builder{Root: root, OutDir: out}
	if err := b.Build(); err != nil {
		t.Fatal(err)
	}
	for _, page := range []string{"index.html", "map.html", "rule/a.html"} {
		html, err := os.ReadFile(filepath.Join(out, page))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(html), "</script><b>") {
			t.Errorf("%s carries a workflow's name as markup", page)
		}
	}
	// The picture is all a rule's page has, so what a call is for is in it.
	if html, _ := os.ReadFile(filepath.Join(out, "rule/a.html")); !strings.Contains(string(html), `"purpose":"Seen first."`) {
		t.Error("rule/a.html does not say what the call is for")
	}
	write(strings.Replace(src, "livw: Seen", "livw[pin it]: Seen", 1))
	if err := b.Build(); err == nil || !strings.Contains(err.Error(), "a.yml:7") {
		t.Errorf("an unreadable annotation built: %v", err)
	}
}

// A path or an operator with no words would stop a build, not only this test.
func TestConditionsHaveWords(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.English, i18n.Japanese} {
		r := &renderer{cfg: config.Config{Lang: lang}}
		for path := range names {
			r.operand(expr.Operand{Path: path})
		}
		for _, src := range []string{
			"a && !(b || c)", "a == 'x' && a != 'x'", "a < 1 && a <= 1 && a > 1 && a >= 1", "a && !b",
			"contains(a, 'x') && !contains(a, 'x')", "startsWith(a, 'x') || endsWith(a, 'x')", "!startsWith(a, 'x') || !endsWith(a, 'x')",
			`contains(fromJSON('["x"]'), a) && !contains(fromJSON('["x"]'), a)`, "always()",
		} {
			if c := r.condition(src); len(c.Clauses) == 0 {
				t.Errorf("%s: %s has no words", lang, src)
			}
		}
	}
}

func TestConditionsKeepTheirBrackets(t *testing.T) {
	r := &renderer{cfg: config.Config{Lang: i18n.Japanese}}
	for src, want := range map[string]string{
		"a && (b || (c && d)) && e": "a and (b or (c and d)) and e",
		"a && !(b || c)":            "a and not (b or c)",
		"(a && b) || !c":            "(a and b) or c",
	} {
		var got []string
		for _, c := range r.condition(src).Clauses {
			if c.Join != "" {
				got = append(got, c.Join)
				continue
			}
			got = append(got, c.Before+c.Test[0].Text+c.After)
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%s: got %s, want %s", src, s, want)
		}
	}
}

// A schedule reads as a time in the site's language and zone, with the cron
// kept behind it; a cron there are no words for stays as written.
func TestScheduleInWords(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	dir := filepath.Join(root, workflow.Dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	const src = "name: Nightly\non:\n  schedule:\n    - cron: '23 0 * * *'\n    - cron: '0 0 1 1 *'\njobs:\n  a:\n    steps:\n      - run: |\n          # livw: Seen first.\n          gh issue pin 1\n"
	if err := os.WriteFile(filepath.Join(dir, "a.yml"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	for conf, want := range map[string]string{
		"":                                 "Daily at 00:23 UTC",
		"lang: ja\ntimezone: Asia/Tokyo\n": "毎日 09:23 JST",
	} {
		if err := os.WriteFile(filepath.Join(root, config.File), []byte(conf), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := (&Builder{Root: root, OutDir: out}).Build(); err != nil {
			t.Fatal(err)
		}
		html, err := os.ReadFile(filepath.Join(out, "rule", "a.html"))
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range []string{
			`"small":"` + want + `\n0 0 1 1 *"`, `"hint":"23 0 * * *\n0 0 1 1 *"`, // the picture
			want + `, 0 0 1 1 *</span>`, // the list
		} {
			if !strings.Contains(string(html), part) {
				t.Errorf("%q: no %s in the page", conf, part)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(root, config.File), []byte("timezone: JST\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := (&Builder{Root: root, OutDir: out}).Build(); err == nil || !strings.Contains(err.Error(), "timezone") {
		t.Errorf("an unknown zone built: %v", err)
	}
}

// A job's guard names what it tests and the lifecycle shows nowhere else: not
// the event that starts it, nor a label that is a state with a line of its own.
func TestGuardsNameWhatAJobTests(t *testing.T) {
	g := example(t, "en")
	r := &renderer{cfg: config.Config{Lang: "en", Kinds: config.Kinds{Labels: []string{"bug", "feature", "docs"}}}, graph: g}
	guards := func(key string) []string {
		var out []string
		for _, j := range r.card(node(t, g, key)).Jobs {
			out = append(out, j.Name+" ["+j.Guard+"]")
		}
		return out
	}
	for key, want := range map[string][]string{
		"triage-new-issues": {"Queue for triage []"},
		// A condition is a job's, so each branch keeps its own.
		"check-bug-reports": {"No steps [Label, Body]", "Steps given [Label, Body]"},
		// needs-info is a state the lifecycle draws, so only the rest is named.
		"resume-on-reply": {"Reporter replied [Pull request, Commenter, Author]"},
	} {
		if got := guards(key); !slices.Equal(got, want) {
			t.Errorf("%s:\n%s", key, strings.Join(got, "\n"))
		}
	}
	if got := r.guard("format('{0}', github.actor) == 'x'"); got != "…" {
		t.Errorf("a test with no words is %q", got)
	}
}
