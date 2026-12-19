package declare

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boykush/livw/internal/github"
)

func ptr(s string) *string { return &s }

func TestParseView(t *testing.T) {
	v, problems := ParseView("v.yaml", []byte("number: 2\nname: Release\nlayout: board\nfilter: \"is:open status:Merged\"\n"))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	want := View{File: "v.yaml", Number: 2, Name: ptr("Release"), Layout: ptr("BOARD_LAYOUT"), Filter: ptr("is:open status:Merged"), FilterLine: 4}
	if !reflect.DeepEqual(v, want) {
		t.Errorf("got %+v, want %+v", v, want)
	}
	if v, problems := ParseView("v.yaml", []byte("number: 3\n")); len(problems) > 0 || v.Name != nil || v.Layout != nil || v.Filter != nil {
		t.Errorf("got %+v, %v; want only the number", v, problems)
	}
}

func TestParseViewProblems(t *testing.T) {
	for src, want := range map[string]string{
		"- 1\n":                     "a view is a mapping",
		"name: x\n":                 "a view needs a number",
		"number: two\n":             `number "two"`,
		"number: -1\n":              `number "-1"`,
		"number: 1\nlayout: list\n": `layout "list" is not board, table or roadmap`,
		"number: 1\nsort: title\n":  `unknown key "sort"`,
		"number: 1\nname: \"\"\n":   "name cannot be empty",
		"number: 1\nfilter: [a]\n":  "filter is not text",
		"number: 1\ngroup-by: x\n":  `unknown key "group-by"`,
	} {
		_, problems := ParseView("v.yaml", []byte(src))
		if len(problems) != 1 || !strings.Contains(problems[0].Message, want) {
			t.Errorf("%q: got %v, want one with %q", src, problems, want)
		}
	}
}

func TestTerms(t *testing.T) {
	got := Terms(`is:open -status:Done,"In review" label:"good first issue" Priority:P1 free text -no:assignee`)
	want := []Term{
		{Key: "is", Values: []string{"open"}},
		{Key: "status", Values: []string{"Done", "In review"}, Not: true},
		{Key: "label", Values: []string{"good first issue"}},
		{Key: "priority", Values: []string{"P1"}},
		{Key: "no", Values: []string{"assignee"}, Not: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestCheckFilter(t *testing.T) {
	p := Project{File: "p.yaml", Fields: []Field{
		{Name: "Status", Options: []Option{{Name: "Todo"}, {Name: "In review"}}},
		{Name: "Work kind", Options: []Option{{Name: "Bug"}}},
	}}
	v := View{File: "v.yaml", FilterLine: 4, Filter: ptr(`is:open -status:todo,"In review",Gone work-kind:Bug,Feature label:ready,missing label:"rel*" assignee:@me no:status`)}
	var got []string
	for _, pr := range CheckFilter(p, v, []Label{{Name: "ready"}}) {
		got = append(got, pr.String())
	}
	want := []string{
		`v.yaml:4: the filter names Status "Gone", which p.yaml does not declare`,
		`v.yaml:4: the filter names Work kind "Feature", which p.yaml does not declare`,
		`v.yaml:4: the filter names label "missing", which .github/livw/labels.yaml does not declare`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if got := CheckFilter(p, v, nil); len(got) != 2 {
		t.Errorf("without a labels file, got %v; want labels left unchecked", got)
	}
}

func TestLoadViews(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"roadmap/project.yaml":       "owner: o\nnumber: 1\nfields:\n  Status:\n    options:\n      - name: Todo\n",
		"roadmap/views/a/view.yaml":  "number: 1\nfilter: status:Todo\n",
		"roadmap/views/a/README.md":  "# A\n",
		"roadmap/views/a/other.yaml": "number: 5\n",
		"roadmap/views/b/view.yaml":  "number: 1\n",
		"roadmap/views/c/README.md":  "",
		"roadmap/views/loose.yaml":   "number: 7\n",
		"roadmap/views/README.md":    "",
	}
	for name, data := range files {
		path := filepath.Join(root, ProjectsDir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	d, problems, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range problems {
		got = append(got, p.String())
	}
	want := []string{
		".github/livw/projects/roadmap/views/b/view.yaml:1: view 1 is declared again, first in .github/livw/projects/roadmap/views/a/view.yaml",
		".github/livw/projects/roadmap/views/c:1: the folder has no view.yaml declaring its view",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems %q\nwant %q", got, want)
	}
	if len(d.Projects) != 1 || len(d.Projects[0].Views) != 1 || d.Projects[0].Views[0].File != ".github/livw/projects/roadmap/views/a/view.yaml" {
		t.Errorf("projects %+v", d.Projects)
	}
}

func TestApplyViews(t *testing.T) {
	f := &fakeProjects{project: github.Project{ID: "P", Title: "Roadmap", Views: []github.View{
		{ID: "V1", Number: 1, Name: "View 1", Layout: "BOARD_LAYOUT"},
		{ID: "V2", Number: 2, Name: "Table", Layout: "TABLE_LAYOUT", Filter: "is:open"},
		{ID: "V3", Number: 3, Name: "Spare", Layout: "TABLE_LAYOUT"},
	}}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	gh := &github.Client{BaseURL: srv.URL, Token: "token", HTTP: srv.Client()}
	d := Project{File: "p.yaml", Owner: "o", Number: 1, Views: []View{
		{File: "v1.yaml", Number: 1, Name: ptr("Release"), Layout: ptr("TABLE_LAYOUT"), Filter: ptr("status:Merged")},
		{File: "v2.yaml", Number: 2, Name: ptr("Table"), Filter: ptr("is:open")},
	}}

	var out strings.Builder
	if err := ApplyProject(&out, gh, d, true); err != nil {
		t.Fatal(err)
	}
	if len(f.viewInputs) > 0 {
		t.Errorf("a dry run wrote %v", f.viewInputs)
	}
	for _, want := range []string{
		`view 1 "View 1": would update name "View 1" → "Release", layout board → table, filter "" → "status:Merged"`,
		`view 2 "Table": up to date`,
		`view 3 "Spare": not declared, left as it is`,
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("dry run says\n%s\nwant %q", out.String(), want)
		}
	}

	if err := ApplyProject(&strings.Builder{}, gh, d, false); err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(f.viewInputs)
	if want := `[{"filter":"status:Merged","layout":"TABLE_LAYOUT","name":"Release","viewId":"V1"}]`; string(got) != want {
		t.Errorf("inputs %s, want %s", got, want)
	}
	f.viewInputs = nil
	if err := ApplyProject(&strings.Builder{}, gh, d, false); err != nil || len(f.viewInputs) > 0 {
		t.Errorf("second apply: %v, wrote %v", err, f.viewInputs)
	}

	d.Views = append(d.Views, View{File: "v9.yaml", Number: 9, Filter: ptr("x")})
	out.Reset()
	err := ApplyProject(&out, gh, d, true)
	if err == nil || !strings.Contains(err.Error(), "v9.yaml") || !strings.Contains(out.String(), "view 9 from v9.yaml: no such view") {
		t.Errorf("got %v and\n%s\nwant view 9 reported", err, out.String())
	}
}
