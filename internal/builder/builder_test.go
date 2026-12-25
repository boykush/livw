package builder

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/boykush/livw/internal/config"
	"github.com/boykush/livw/internal/declare"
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
	i := slices.IndexFunc(g.Nodes, func(n *graph.Node) bool { return n.Key == key })
	if i < 0 {
		t.Fatalf("no %s", key)
	}
	return g.Nodes[i]
}

// The demo tells one story in two languages, so only its words may differ.
func TestExamplesMatch(t *testing.T) {
	en, ja := example(t, "en"), example(t, "ja")
	if len(en.Nodes) != len(ja.Nodes) {
		t.Fatalf("%d and %d rules", len(en.Nodes), len(ja.Nodes))
	}
	for i, n := range en.Nodes {
		m := ja.Nodes[i]
		if n.Key != m.Key || !reflect.DeepEqual(n.In, m.In) || !reflect.DeepEqual(n.From, m.From) || !reflect.DeepEqual(n.Out, m.Out) {
			t.Errorf("%s differs", n.Key)
		}
	}
}

func TestLifecycleOfOneKind(t *testing.T) {
	g := example(t, "en")
	ask, decide := node(t, g, "check-bug-reports.ask"), node(t, g, "decide-on-features.ask")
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
	triage := node(t, g, "triage-new-issues.triage")
	var next []string
	for _, l := range g.Next(triage.Out[0]) {
		next = append(next, l.Node.Key+" "+string(l.Starts))
	}
	if want := []string{"check-bug-reports.ask yes", "check-bug-reports.accept yes", "decide-on-features.ask yes"}; !slices.Equal(next, want) {
		t.Errorf("got %v, want %v", next, want)
	}
	// GITHUB_TOKEN raises the event, and no workflow starts on it.
	for _, l := range g.Next(node(t, g, "document-features.document").Out[0]) {
		if l.Starts != graph.StartsNo {
			t.Errorf("%s starts: %s", l.Node.Key, l.Starts)
		}
	}
	if from := node(t, g, "resume-on-reply.resume").From; len(from) != 1 || from[0].Arg != "needs-info" {
		t.Errorf("picks up from %v", from)
	}
}

func TestWorkflowsInTheOrderAnIssueMeetsThem(t *testing.T) {
	g := example(t, "en")
	var got []string
	for _, n := range g.InOrder() {
		got = append(got, n.Key)
	}
	if len(got) != len(g.Nodes) || got[0] != "triage-new-issues.triage" || got[1] != "check-bug-reports.ask" {
		t.Errorf("got %v", got)
	}
}

func TestPictureOfOneRule(t *testing.T) {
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
		// Cleanup closes as not planned, which this rule's condition rules out.
		"document-features.document": {
			"job document > state issues.opened yes",
			"state issues.closed > job document yes",
			"state issues.opened > next triage-new-issues.triage no",
		},
		// A rule leads only to where it leaves the issue, not where its sibling does.
		"check-bug-reports.ask": {
			"before triage-new-issues.triage > state issues.labeled:triage yes",
			"job ask > state issue_comment.created#issue yes",
			"job ask > state issues.labeled:needs-info yes",
			"state issue_comment.created#issue > next resume-on-reply.resume no",
			"state issues.labeled:needs-info > next close-silent-issues.close from",
			"state issues.labeled:needs-info > next resume-on-reply.resume from",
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
	v := values[node(t, r.graph, "decide-on-features.ask")]
	if want := []string{"issues.labeled"}; !slices.Equal(v["trigger"], want) || len(v) != 1 {
		t.Errorf("a rule that starts on a label matches %v", v)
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
	const src = "# livw: enabled\nname: </script><b>x\non: issues\njobs:\n  a:\n    name: </script><b>y\n    steps:\n      - run: |\n          # livw: Seen first.\n          gh issue pin 1\n"
	write(src)
	b := &Builder{Root: root, OutDir: out}
	if err := b.Build(); err != nil {
		t.Fatal(err)
	}
	for _, page := range []string{"index.html", "map.html", "rule/a.a.html"} {
		html, err := os.ReadFile(filepath.Join(out, page))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(html), "</script><b>") {
			t.Errorf("%s carries a name as markup", page)
		}
	}
	// The picture is all a rule's page has, so what a call is for is in it.
	if html, _ := os.ReadFile(filepath.Join(out, "rule/a.a.html")); !strings.Contains(string(html), `"purpose":"Seen first."`) {
		t.Error("rule/a.a.html does not say what the call is for")
	}
	write(strings.Replace(src, "livw: Seen", "livw[pin it]: Seen", 1))
	if err := b.Build(); err == nil || !strings.Contains(err.Error(), "a.yml:9") {
		t.Errorf("an unreadable annotation built: %v", err)
	}
}

// A repository whose workflows are none of them livw's gets a site that says
// so, not an error.
func TestBuildWithNoEnabledWorkflow(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	dir := filepath.Join(root, workflow.Dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ci.yml"), []byte("name: CI\non: push\njobs:\n  a:\n    steps: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := (&Builder{Root: root, OutDir: out}).Build(); err != nil {
		t.Fatal(err)
	}
	want := i18n.T(i18n.English, "list.empty")
	for _, page := range []string{"index.html", "map.html"} {
		html, err := os.ReadFile(filepath.Join(out, page))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(html), want) {
			t.Errorf("%s does not say there is nothing to draw", page)
		}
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
			"success() || failure() || cancelled() || !always()", "contains('x,y', a) && !contains('x,y', a)",
			"contains(join(github.event.issue.labels.*.name, ','), 'x')",
		} {
			if c := r.condition(src); len(c.Clauses) == 0 {
				t.Errorf("%s: %s has no words", lang, src)
			}
		}
	}
}

// The state of the steps before, a property looked for in a string written
// out, and a label looked for in the labels joined into one, each have words.
func TestConditionsInWords(t *testing.T) {
	r := &renderer{cfg: config.Config{Lang: i18n.English}}
	for src, want := range map[string]string{
		"!cancelled() && failure()":                                         "not Run cancelled and A step before failed",
		"contains('opened,edited', github.event.action)":                    "Activity is part of opened,edited",
		"contains(toJSON(github.event.issue.labels.*.name), 'ready')":       "Label contains ready",
		"GitHub.Event.Workflow_Run.Conclusion == 'success'":                 "Run conclusion = success",
		"github.event.pull_request.draft && github.ref_name != 'main'":      "PR draft is set and Ref name ≠ main",
		"startswith(github.event.pull_request.head.ref, 'release/')":        "PR branch starts with release/",
		"github.event.sender.login == github.repository_owner":              "Sender = Repository owner",
		"github.event.review.state == 'approved' || github.base_ref == 'x'": "Review state = approved or PR base branch = x",
	} {
		var got []string
		for _, c := range r.condition(src).Clauses {
			if c.Join != "" {
				got = append(got, c.Join)
				continue
			}
			var words []string
			for _, t := range c.Test {
				words = append(words, t.Text)
			}
			got = append(got, c.Before+strings.Join(words, " ")+c.After)
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%s: got %s, want %s", src, s, want)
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
	const src = "# livw: enabled\nname: Nightly\non:\n  schedule:\n    - cron: '23 0 * * *'\n    - cron: '0 0 1 1 *'\njobs:\n  a:\n    steps:\n      - run: |\n          # livw: Seen first.\n          gh issue pin 1\n"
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
		html, err := os.ReadFile(filepath.Join(out, "rule", "a.a.html"))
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

// A rule is a job: its triggers are its workflow's as on: writes them, and its
// guard names all that its own `if:` tests.
func TestARuleIsAJob(t *testing.T) {
	g := example(t, "en")
	r := &renderer{cfg: config.Config{Lang: "en"}, graph: g}
	for key, want := range map[string]string{
		"triage-new-issues.triage": "Opened / Reopened | ",
		"check-bug-reports.ask":    "Labeled | Trigger label, Label, Body",
		"check-bug-reports.accept": "Labeled | Trigger label, Label, Body",
		"resume-on-reply.resume":   "Commented | Pull request, Label, Commenter, Author",
	} {
		c := r.card(node(t, g, key))
		if got := strings.Join(c.Starts, " / ") + " | " + c.Guard; got != want {
			t.Errorf("%s: %s", key, got)
		}
	}
	if got := r.guard("format('{0}', github.actor) == 'x'"); got != "…" {
		t.Errorf("a test with no words is %q", got)
	}
}

// A job that needs another starts when that one is done: the line comes from
// it, not from the workflow's triggers.
func TestNeedsLinkRules(t *testing.T) {
	const src = `name: Pair
on:
  issues:
    types: [opened]
jobs:
  first:
    name: When opened, mark it
    steps:
      - run: |
          # livw: Seen.
          gh issue edit "$N" --add-label seen
  second:
    name: Once marked, pin it
    needs: first
    steps:
      - run: |
          # livw: Kept on top.
          gh issue pin "$N"
`
	w, problems := workflow.Parse("pair.yml", []byte(src))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	g := graph.Build([]*workflow.Workflow{w}, config.Kinds{})
	r := &renderer{cfg: config.Config{Lang: "en"}, graph: g}
	first, second := node(t, g, "pair.first"), node(t, g, "pair.second")
	if len(second.After) != 1 || second.After[0] != first || len(g.Then(first)) != 1 {
		t.Fatalf("second waits for %v", second.After)
	}
	for _, l := range g.Next(graph.Emit{Port: graph.Port{Event: "issues.opened"}, Starts: graph.StartsYes}) {
		if l.Node == second {
			t.Error("an event starts the rule that waits")
		}
	}
	if c := r.card(second); !slices.Equal(c.After, []string{"pair.first"}) {
		t.Errorf("the card waits for %v", c.After)
	}
	var lines []string
	for _, l := range r.picture(second).Lines {
		lines = append(lines, l.From+" > "+l.To)
	}
	if want := []string{"before pair.first > job second"}; !slices.Equal(lines, want) {
		t.Errorf("lines %v", lines)
	}
	if order := g.InOrder(); len(order) != 2 || order[1] != second {
		t.Errorf("order %v", order)
	}
}

// A rule that would start itself is not drawn doing so: what it hands an issue
// on to is.
func TestNoLineBackToItself(t *testing.T) {
	const src = `name: Replies
on:
  issue_comment:
    types: [created]
jobs:
  answer:
    name: When someone comments, answer
    steps:
      - env:
          GH_TOKEN: ${{ secrets.APP_TOKEN }}
        run: |
          # livw: Says it was seen.
          gh issue comment "$N" --body "Seen."
`
	w, problems := workflow.Parse("replies.yml", []byte(src))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	g := graph.Build([]*workflow.Workflow{w}, config.Kinds{})
	r := &renderer{cfg: config.Config{Lang: "en"}, graph: g}
	n := node(t, g, "replies.answer")
	for _, l := range r.picture(n).Lines {
		if strings.Contains(l.From, "replies.answer") || strings.Contains(l.To, "replies.answer") {
			t.Errorf("a line to itself: %s > %s", l.From, l.To)
		}
	}
	for _, a := range r.acts("", n) {
		if len(a.Stops) > 0 || len(a.Unsure) > 0 {
			t.Errorf("the call names itself: %v %v", a.Stops, a.Unsure)
		}
	}
}

// A workflow can be chosen on the lifecycle, so the branches of one show side
// by side. A rule's page does not lead there: the nav above does.
func TestTheLifecycleOffersAWorkflow(t *testing.T) {
	out := t.TempDir()
	b := &Builder{Root: "../../examples/en", OutDir: out}
	if err := b.Build(); err != nil {
		t.Fatal(err)
	}
	read := func(page string) string {
		html, err := os.ReadFile(filepath.Join(out, page))
		if err != nil {
			t.Fatal(err)
		}
		return string(html)
	}
	for _, page := range []string{"index.html", "rule/check-bug-reports.ask.html"} {
		if strings.Contains(read(page), `map.html?`) {
			t.Errorf("%s leads to the lifecycle from under its picture", page)
		}
	}
	if !strings.Contains(read("map.html"), `"flow":"check-bug-reports","file":"check-bug-reports.yml"`) {
		t.Error("a rule on the lifecycle does not say which workflow it is in")
	}
	if !strings.Contains(read("map.html"), `<option value="check-bug-reports">check-bug-reports.yml</option>`) {
		t.Error("the lifecycle offers no choice of workflow")
	}
}

// CODEOWNERS says who owns a rule's workflow and the declarations it relies
// on; without a matching line the page says nothing of owners.
func TestOwners(t *testing.T) {
	out := t.TempDir()
	if err := (&Builder{Root: "../../examples/en", OutDir: out}).Build(); err != nil {
		t.Fatal(err)
	}
	read := func(page string) string {
		html, err := os.ReadFile(filepath.Join(out, page))
		if err != nil {
			t.Fatal(err)
		}
		return string(html)
	}
	ask := read("rule/check-bug-reports.ask.html")
	for _, want := range []string{
		`<a class="owner" href="https://github.com/orgs/example-org/teams/triage">@example-org/triage</a>`,
		`<a class="owner" href="https://github.com/octocat">@octocat</a>`,
		`<a class="owner" href="https://github.com/orgs/example-org/teams/platform">@example-org/platform</a>`,
	} {
		if !strings.Contains(ask, want) {
			t.Errorf("check-bug-reports.ask lacks %s", want)
		}
	}
	if doc := read("rule/document-features.document.html"); !strings.Contains(doc, `<span class="owner">docs@example.com</span>`) {
		t.Error("an email owner is not shown as written")
	}
	m := read("map.html")
	if !strings.Contains(m, `<option value="@example-org/product">@example-org/product</option>`) || !strings.Contains(m, `"owners":["@example-org/product"]`) {
		t.Error("the lifecycle cannot be narrowed by owner")
	}

	root := t.TempDir()
	dir := filepath.Join(root, workflow.Dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := "# livw: enabled\nname: a\non: issues\njobs:\n  a:\n    name: a\n    steps:\n      - run: |\n          # livw: Seen first.\n          gh issue pin 1\n"
	if err := os.WriteFile(filepath.Join(dir, "a.yml"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "CODEOWNERS"), []byte("*.md @docs\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := (&Builder{Root: root, OutDir: out}).Build(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(read("rule/a.a.html"), `class="owners"`) {
		t.Error("a rule no line owns has an owners slot")
	}
}

// The Status of a Project is read as a state machine, its options the states
// in their declared order, and the rules that set one the transitions into
// it, each from the Statuses the lifecycle says an issue comes from.
func TestStatusAsAStateMachine(t *testing.T) {
	root := filepath.Join("..", "..", "examples", "en")
	d, _, err := declare.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	r := &renderer{cfg: config.Config{Lang: "en"}, graph: example(t, "en"), decl: d}
	machines := r.machines()
	if len(machines) != 1 || machines[0].Project != "roadmap" {
		t.Fatalf("machines %+v", machines)
	}
	var got []string
	for _, s := range machines[0].States {
		got = append(got, s.Name+" "+s.Tone)
		for _, in := range s.In {
			var from []string
			for _, f := range in.From {
				from = append(from, f.Name)
			}
			got = append(got, fmt.Sprintf("  %s > %s: %s", strings.Join(from, "+"), s.Name, in.Href))
		}
	}
	want := []string{
		"Triage gray",
		"   > Triage: rule/triage-new-issues.triage.html",
		"Needs info orange",
		"  Triage > Needs info: rule/check-bug-reports.ask.html",
		"Todo green",
		"  Triage > Todo: rule/check-bug-reports.accept.html",
		"   > Todo: rule/resume-on-reply.resume.html",
		"In progress amber",
		"   > In progress: rule/start-work.start.html",
		"In review blue",
		"Done purple",
		"   > Done: rule/document-features.document.html",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A rule that sets no Status is passed through to the rules before it, and
// one that starts a chain enters from outside the Project.
func TestTransitionsFollowTheChain(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, workflow.Dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	set := func(option string) string {
		return "        env:\n          GH_TOKEN: ${{ secrets.APP }}\n        run: |\n" +
			"          # livw[graphql updateProjectV2ItemFieldValue project=p field=Status option=" + option + "]: Shows it.\n" +
			"          gh api graphql -f query=x\n"
	}
	label := func(l string) string {
		return "        env:\n          GH_TOKEN: ${{ secrets.APP }}\n        run: |\n          # livw: Hands it on.\n          gh issue edit 1 --add-label " + l + "\n"
	}
	files := map[string]string{
		"a.yml": "# livw: enabled\nname: a\non:\n  issues:\n    types: [opened]\njobs:\n  a:\n    steps:\n      - " + strings.TrimPrefix(set("A"), "        ") + "      - " + strings.TrimPrefix(label("x"), "        "),
		"b.yml": "# livw: enabled\nname: b\non:\n  issues:\n    types: [labeled]\njobs:\n  b:\n    if: github.event.label.name == 'x'\n    steps:\n      - " + strings.TrimPrefix(label("y"), "        "),
		"c.yml": "# livw: enabled\nname: c\non:\n  issues:\n    types: [labeled]\njobs:\n  c:\n    if: github.event.label.name == 'y'\n    steps:\n      - " + strings.TrimPrefix(set("C"), "        "),
		"d.yml": "# livw: enabled\nname: d\non:\n  schedule:\n    - cron: '0 0 * * *'\njobs:\n  d:\n    steps:\n      - " + strings.TrimPrefix(set("A"), "        "),
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	flows, problems, err := workflow.Load(root)
	if err != nil || len(problems) > 0 {
		t.Fatal(err, problems)
	}
	p, found := declare.ParseProject("p.yaml", []byte("owner: o\nnumber: 1\nfields:\n  Status:\n    options: [{name: A}, {name: B}, {name: C}]\n"))
	if len(found) > 0 {
		t.Fatal(found)
	}
	p.Name = "p"
	r := &renderer{cfg: config.Config{Lang: "en"}, graph: graph.Build(flows, config.Kinds{}), decl: &declare.Declarations{Projects: []declare.Project{p}}}
	f, _ := p.Status()
	var got []string
	for _, s := range r.machine(p, f).States {
		for _, in := range s.In {
			got = append(got, fmt.Sprintf("%v > %s", in.From, s.Name))
		}
	}
	want := []string{"[] > A", "[] > A", "[{A gray}] > C"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A push to the default branch alone starts a rule on a pull request's merge:
// its list says so, and so does its guard.
func TestPushToTheDefaultBranchReadsAsAMerge(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	dir := filepath.Join(root, workflow.Dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	const src = "# livw: enabled\nname: Merged\non:\n  push:\n    branches: [trunk]\njobs:\n  a:\n    steps:\n      - run: |\n          # livw: Marks it merged.\n          gh issue edit 1 --add-label merged\n"
	if err := os.WriteFile(filepath.Join(dir, "a.yml"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	for conf, want := range map[string][]string{
		"default-branch: trunk\n":           {`"event":"pull_request.closed"`, `"starts":["PR merged"]`, `"guard":"PR merged"`},
		"lang: ja\ndefault-branch: trunk\n": {`"starts":["PR マージ"]`, `"guard":"PR のマージ"`},
		"":                                  {`"event":"push"`, `"starts":["Push"]`},
	} {
		if err := os.WriteFile(filepath.Join(root, config.File), []byte(conf), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := (&Builder{Root: root, OutDir: out}).Build(); err != nil {
			t.Fatal(err)
		}
		html, err := os.ReadFile(filepath.Join(out, "map.html"))
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range want {
			if !strings.Contains(string(html), part) {
				t.Errorf("%q: no %s in the lifecycle", conf, part)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(root, config.File), []byte("default-branch: ''\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := (&Builder{Root: root, OutDir: out}).Build(); err == nil || !strings.Contains(err.Error(), "default-branch") {
		t.Errorf("an empty default branch built: %v", err)
	}
}

// Where a Project declares from, its Status is the declared transitions, each
// with the rules on it: a rule goes where the lifecycle says it comes from,
// else on every transition into its Status. An option in no transition stays
// apart, and transitions into one Status that the same rules move join.
func TestDeclaredTransitions(t *testing.T) {
	for lang, want := range map[string][]string{
		"en": {
			"> Triage: rule/triage-new-issues.triage.html",
			"Triage > Needs info: rule/check-bug-reports.ask.html",
			"Triage > Todo: rule/check-bug-reports.accept.html rule/resume-on-reply.resume.html",
			"Needs info > Todo: rule/resume-on-reply.resume.html",
			"Todo > In progress: rule/start-work.start.html",
			"In progress > Done: rule/document-features.document.html",
			"apart: In review",
		},
		"ja": {
			"> トリアージ中: rule/triage-new-issues.triage.html",
			"トリアージ中 > 返信待ち: rule/check-bug-reports.ask.html",
			"トリアージ中 > 未着手: rule/check-bug-reports.accept.html rule/resume-on-reply.resume.html",
			"返信待ち > 未着手: rule/resume-on-reply.resume.html",
			"未着手 > 作業中: rule/start-work.start.html",
			"作業中 > レビュー中:",
			"レビュー中 > 完了: rule/document-features.document.html",
			"apart:",
		},
	} {
		d, _, err := declare.Load(filepath.Join("..", "..", "examples", lang))
		if err != nil {
			t.Fatal(err)
		}
		r := &renderer{cfg: config.Config{Lang: i18n.Lang(lang)}, graph: example(t, lang), decl: d}
		// The drawing script's data carries each rule's page, which its card
		// opens.
		ms, data := r.machinesAndFlows()
		var got []string
		for _, e := range data[0].Edges {
			var hrefs []string
			for _, t := range e.Rules {
				hrefs = append(hrefs, t.Href)
			}
			got = append(got, strings.TrimSpace(fmt.Sprintf("%s > %s: %s", strings.Join(e.From, "+"), e.To, strings.Join(hrefs, " "))))
		}
		got = append(got, strings.TrimSpace("apart: "+strings.Join(ms[0].Flow.Apart, " ")))
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", lang, got, want)
		}
	}
}

// The same rules moving an item from two Statuses make one edge from both, a
// rule setting a Status the Project does not declare enters it from outside,
// and a Project without from keeps the plain state machine.
func TestTransitionsJoin(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, workflow.Dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := func(name, event, option string) string {
		return "# livw: enabled\nname: " + name + "\non:\n  issues:\n    types: [" + event + "]\njobs:\n  " + name + ":\n    runs-on: ubuntu-latest\n    steps:\n      - run: |\n          # livw: Moves it.\n          gh project item-edit 1 --owner o --url \"$U\" --field Status --value " + option + "\n"
	}
	for name, s := range map[string]string{"a.yml": src("a", "assigned", "C"), "b.yml": src("b", "closed", "Z")} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	flows, problems, err := workflow.Load(root)
	if err != nil || len(problems) > 0 {
		t.Fatal(err, problems)
	}
	for decl, want := range map[string][]string{
		"[{name: A}, {name: B, from: [A]}, {name: C, from: [A, B]}]": {"> A", "A > B", "A+B > C: a", "> Z: b"},
		"[{name: A}, {name: B}, {name: C}]":                          nil,
	} {
		p, found := declare.ParseProject("p.yaml", []byte("owner: o\nnumber: 1\nfields:\n  Status:\n    options: "+decl+"\n"))
		if len(found) > 0 {
			t.Fatal(found)
		}
		p.Name = "p"
		r := &renderer{cfg: config.Config{Lang: "en"}, graph: graph.Build(flows, config.Kinds{}), decl: &declare.Declarations{Projects: []declare.Project{p}}}
		ms := r.machines()
		if want == nil {
			if len(ms) > 0 {
				t.Errorf("%s: a Project without from is drawn", decl)
			}
			continue
		}
		m := ms[0]
		if m.Flow == nil {
			t.Fatalf("%s: no flow", decl)
		}
		var got []string
		for _, e := range m.Flow.Edges {
			var rules []string
			for _, t := range e.Rules {
				rules = append(rules, t.Rule)
			}
			line := strings.Join(e.From, "+") + " > " + e.To
			if len(rules) > 0 {
				line += ": " + strings.Join(rules, " ")
			}
			got = append(got, strings.TrimSpace(line))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", decl, got, want)
		}
	}
}

// A Status page is built where a Project declares which Status an item moves
// to from which, and the top of every page leads to it; without from, or
// without a declaration, there is neither.
func TestStatusPage(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	dir := filepath.Join(root, workflow.Dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	const src = "# livw: enabled\nname: a\non:\n  issues:\n    types: [opened]\njobs:\n  a:\n    runs-on: ubuntu-latest\n    steps:\n      - run: |\n          # livw: Plans it.\n          gh project item-edit 1 --owner o --url \"$U\" --field Status --value Todo\n"
	if err := os.WriteFile(filepath.Join(dir, "a.yml"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	build := func() {
		t.Helper()
		if err := (&Builder{Root: root, OutDir: out}).Build(); err != nil {
			t.Fatal(err)
		}
	}
	build()
	if _, err := os.Stat(filepath.Join(out, "status.html")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a site without a declared Project has a Status page: %v", err)
	}
	pd := filepath.Join(root, declare.ProjectsDir, "p")
	if err := os.MkdirAll(pd, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(options string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(pd, declare.ProjectFile), []byte("owner: o\nnumber: 1\nfields:\n  Status:\n    options: "+options+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("[{name: Todo}, {name: Done}]")
	build()
	if _, err := os.Stat(filepath.Join(out, "status.html")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a Project that declares no from has a Status page: %v", err)
	}
	if index, _ := os.ReadFile(filepath.Join(out, "index.html")); strings.Contains(string(index), `href="status.html"`) {
		t.Error("the top leads to a Status page no Project has")
	}
	write("[{name: Todo}, {name: Done, from: [Todo]}]")
	build()
	page, err := os.ReadFile(filepath.Join(out, "status.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{`class="flow-map"`, `"flows":[`, `flow.js`} {
		if !strings.Contains(string(page), part) {
			t.Errorf("no %s on the Status page", part)
		}
	}
	for _, name := range []string{"index.html", "map.html", "status.html"} {
		html, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(html), `href="status.html"`) {
			t.Errorf("%s does not lead to the Status page", name)
		}
	}
	if err := os.RemoveAll(filepath.Join(root, declare.Dir)); err != nil {
		t.Fatal(err)
	}
	build()
	if _, err := os.Stat(filepath.Join(out, "status.html")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the Status page stays once its declaration goes: %v", err)
	}
}

// A rule that sets a Status from one its from does not name fails livw check;
// one that sets a Status without from does not, as that part is not declared.
func TestStrays(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, workflow.Dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	set := func(option string) string {
		return "      - run: |\n          # livw: Moves it.\n          gh project item-edit 1 --owner o --url \"$U\" --field Status --value " + option + "\n"
	}
	label := "      - run: |\n          # livw: Hands it on.\n          gh issue edit 1 --add-label x\n"
	files := map[string]string{
		"a.yml": "# livw: enabled\nname: a\non:\n  issues:\n    types: [opened]\njobs:\n  a:\n    runs-on: ubuntu-latest\n    steps:\n" + set("A") + label,
		"b.yml": "# livw: enabled\nname: b\non:\n  issues:\n    types: [labeled]\njobs:\n  b:\n    runs-on: ubuntu-latest\n    if: github.event.label.name == 'x'\n    steps:\n" + set("C") + set("D"),
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	flows, problems, err := workflow.Load(root)
	if err != nil || len(problems) > 0 {
		t.Fatal(err, problems)
	}
	p, found := declare.ParseProject("p.yaml", []byte("owner: o\nnumber: 1\nfields:\n  Status:\n    options:\n      - name: A\n      - name: B\n        from: [A]\n      - name: C\n        from: [B]\n      - name: D\n"))
	if len(found) > 0 {
		t.Fatal(found)
	}
	p.Name = "p"
	got, err := Strays(root, flows, &declare.Declarations{Projects: []declare.Project{p}})
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, g := range got {
		lines = append(lines, g.String())
	}
	want := []string{`p.yaml:9: rule "b" sets Status "C" on an issue that comes from "A", which option "C" does not name in from`}
	if !slices.Equal(lines, want) {
		t.Errorf("got %q, want %q", lines, want)
	}
}

// A rule waiting for a run of a workflow livw does not read starts on that
// run's end, said with the workflow's name, and follows the rule whose
// workflow starts it.
func TestARunLeadsOn(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	dir := filepath.Join(root, workflow.Dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]string{
		"tag.yml": "# livw: enabled\nname: Tag\non: workflow_dispatch\njobs:\n  tag:\n    steps:\n      - run: gh workflow run release.yml\n" +
			"  staging:\n    needs: tag\n    steps:\n      - run: |\n          # livw: Staged.\n          gh issue edit 1 --add-label staging\n",
		"release.yml": "name: Release\non: workflow_dispatch\njobs: {}\n",
		"verified.yml": "# livw: enabled\nname: Verified\non:\n  workflow_run:\n    workflows: [Release]\n    types: [completed]\n" +
			"jobs:\n  verified:\n    steps:\n      - run: |\n          # livw: Verified.\n          gh issue edit 1 --add-label verified\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for conf, want := range map[string]string{"": "Release completed", "lang: ja\n": "Release の完了"} {
		if err := os.WriteFile(filepath.Join(root, config.File), []byte(conf), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := (&Builder{Root: root, OutDir: out}).Build(); err != nil {
			t.Fatal(err)
		}
		lifecycle, err := os.ReadFile(filepath.Join(out, "map.html"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(lifecycle), `"starts":["`+want+`"]`) {
			t.Errorf("%q: the list does not start it on %s", conf, want)
		}
		page, err := os.ReadFile(filepath.Join(out, "rule", "verified.verified.html"))
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range []string{`"title":"` + want + `"`, `"id":"before tag.staging"`} {
			if !strings.Contains(string(page), part) {
				t.Errorf("%q: no %s on the rule's page", conf, part)
			}
		}
	}
}

// An event livw knows now is drawn by each type on: names, in either language:
// on a rule's page, in the list and in the lifecycle, and offered as a trigger.
// A dispatch is drawn by the name its sender gives it, and a check as nothing
// a person does.
func TestEveryEventIsDrawnByType(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	dir := filepath.Join(root, workflow.Dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	const act = "jobs:\n  a:\n    steps:\n      - run: |\n          # livw: Marks it.\n          gh issue edit 1 --add-label x\n"
	for name, on := range map[string]string{
		"release.yml":  "release:\n    types: [published]",
		"dispatch.yml": "repository_dispatch:\n    types: [deploy]",
		"check.yml":    "check_run:\n    types: [completed]",
	} {
		src := "# livw: enabled\nname: " + name + "\non:\n  " + on + "\n" + act
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for conf, want := range map[string][]string{
		"":           {"Release published", "deploy (repository dispatch)", "Check run completed"},
		"lang: ja\n": {"リリース公開", "deploy（リポジトリディスパッチ）", "チェック実行完了"},
	} {
		if err := os.WriteFile(filepath.Join(root, config.File), []byte(conf), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := (&Builder{Root: root, OutDir: out}).Build(); err != nil {
			t.Fatal(err)
		}
		lifecycle, err := os.ReadFile(filepath.Join(out, "map.html"))
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range want {
			if !strings.Contains(string(lifecycle), `"starts":["`+w+`"]`) {
				t.Errorf("%q: the list does not start a rule on %s", conf, w)
			}
		}
		for _, part := range []string{`"release.published":{"text":"` + want[0] + `","tone":"gray","people":true}`, `"check_run.completed":{"text":"` + want[2] + `","tone":"gray"}`, `value="release.published"`} {
			if !strings.Contains(string(lifecycle), part) {
				t.Errorf("%q: no %s in the lifecycle", conf, part)
			}
		}
		for file, part := range map[string]string{
			"release.yml.a.html":  `"title":"` + want[0] + `","tone":"gray","code":"release.published","people":true`,
			"dispatch.yml.a.html": `"title":"` + want[1] + `"`,
			"check.yml.a.html":    `"title":"` + want[2] + `","tone":"gray","code":"check_run.completed"}`,
		} {
			page, err := os.ReadFile(filepath.Join(out, "rule", strings.Replace(file, ".yml", "", 1)))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(page), part) {
				t.Errorf("%q: no %s on %s", conf, part, file)
			}
		}
	}
}

// A rule that changes a pull request leads to the rule that starts on what it
// did, and a merge is drawn as one, apart from a closing.
func TestPictureOfAPullRequestRule(t *testing.T) {
	for _, lang := range []i18n.Lang{"en", "ja"} {
		g := example(t, string(lang))
		r := &renderer{cfg: config.Config{Lang: lang}, graph: g}
		var got []string
		for _, l := range r.picture(node(t, g, "merge-pull-requests.merge")).Lines {
			got = append(got, l.From+" > "+l.To+" "+l.How)
		}
		slices.Sort(got)
		want := []string{
			"before approve-pull-requests.approve > state pull_request.labeled:ready-to-merge yes",
			"job merge > state pull_request.closed#merged yes",
			"state pull_request.labeled:ready-to-merge > job merge yes",
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s:\n%s", lang, strings.Join(got, "\n"))
		}
		for _, b := range r.picture(node(t, g, "merge-pull-requests.merge")).Boxes {
			if b.ID == "state pull_request.closed#merged" && b.Title != i18n.Event(lang, "pull_request.merged") {
				t.Errorf("%s: a merge is drawn as %q", lang, b.Title)
			}
		}
	}
}

func TestAgentsRuleSaysWhatItMayDo(t *testing.T) {
	g := example(t, "en")
	n := node(t, g, "review-features.agent")
	r := &renderer{graph: g, cfg: config.Config{Lang: "en"}}
	acts := r.acts((source{"o/r", "https://github.com/o/r/blob/x/"}).file(n.Flow.File), n)
	if len(acts) != 1 || !acts[0].May || acts[0].Does[0].Arg != "accepted" {
		t.Fatalf("got %+v", acts)
	}
	if want := "https://github.com/o/r/blob/x/.github/workflows/review-features.md?plain=1#L"; !strings.HasPrefix(acts[0].Href, want) {
		t.Errorf("GitHub numbers the lines of Markdown only as text: %s", acts[0].Href)
	}
	if acts := r.acts("", node(t, g, "accept-features.accept")); acts[0].May {
		t.Error("a script's call is no matter of deciding")
	}
}

func TestAgentsRuleIsTagged(t *testing.T) {
	g := example(t, "en")
	agent, script := node(t, g, "review-features.agent"), node(t, g, "accept-features.accept")
	r := &renderer{graph: g, cfg: config.Config{Lang: "en"}}
	if !r.card(agent).Agent || r.card(script).Agent {
		t.Error("the lifecycle tags the agent's rule alone")
	}
	around, err := r.frame("", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range around.Items {
		if i.Agent != (i.Key == agent.Key) {
			t.Errorf("the list has %s as an agent's: %v", i.Key, i.Agent)
		}
	}
	for _, n := range []*graph.Node{agent, script} {
		v, err := r.rule(n, "../")
		if err != nil {
			t.Fatal(err)
		}
		if v.Agent != (n == agent) {
			t.Errorf("the page of %s says an agent's: %v", n.Key, v.Agent)
		}
	}
	for _, b := range r.picture(script).Boxes {
		if b.Agent != (b.ID == "before "+agent.Key) {
			t.Errorf("beside the agent's rule, %s is tagged: %v", b.ID, b.Agent)
		}
	}
}
