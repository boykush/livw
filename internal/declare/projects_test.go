package declare

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boykush/livw/internal/github"
)

func TestParseProject(t *testing.T) {
	src := `owner: boykush
number: 6
fields:
  Status:
    options:
      - name: Todo
      - name: Implementing
        description: Being built
        color: yellow
    remove: [Stale]
`
	p, problems := ParseProject("p.yaml", []byte(src))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	want := Project{File: "p.yaml", Owner: "boykush", Number: 6, Fields: []Field{{
		Name: "Status", Line: 4, Remove: []string{"Stale"},
		Options: []Option{{Name: "Todo", Line: 6}, {Name: "Implementing", Color: "YELLOW", Description: "Being built", Line: 7}},
	}}}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("got %+v, want %+v", p, want)
	}
}

func TestParseProjectProblems(t *testing.T) {
	const head = "owner: o\nnumber: 1\n"
	for src, want := range map[string]string{
		"- a\n":                          "a Project is a mapping",
		"number: 1\n":                    "needs an owner",
		"owner: o\n":                     "needs a number",
		"owner: o\nnumber: six\n":        `number "six"`,
		"owner: o\nnumber: 0\n":          `number "0"`,
		head + "title: x\n":              `unknown key "title"`,
		head + "fields: [a]\n":           "fields is a mapping",
		head + "fields:\n  Status: {}\n": "declares no options",
		head + "fields:\n  Status:\n    options: []\n":                                    "declares no options",
		head + "fields:\n  Status:\n    options:\n      - color: red\n":                   "an option needs a name",
		head + "fields:\n  Status:\n    options:\n      - name: \" \"\n":                  "an option needs a name",
		head + "fields:\n  Status:\n    options:\n      - Todo\n":                         "an option is a mapping",
		head + "fields:\n  Status:\n    options:\n      - name: a\n        colour: red\n": `unknown key "colour"`,
		head + "fields:\n  Status:\n    options:\n      - name: a\n        color: teal\n": `color "teal" is not one of`,
		head + "fields:\n  Status:\n    options:\n      - name: a\n      - name: A\n":     `option "A" is declared again, first at line 6`,
		head + "fields:\n  Status:\n    options:\n      - name: a\n    remove: [A]\n":     `option "a" is both declared and removed`,
		head + "fields:\n  Status:\n    options:\n      - name: a\n    sort: x\n":         `unknown key "sort"`,
	} {
		_, problems := ParseProject("p.yaml", []byte(src))
		if len(problems) != 1 || !strings.Contains(problems[0].Message, want) {
			t.Errorf("%q: got %v, want one with %q", src, problems, want)
		}
	}
}

func TestLoadProjects(t *testing.T) {
	root := t.TempDir()
	src := "owner: o\nnumber: 1\nfields:\n  Status:\n    options:\n      - name: Todo\n"
	for name, data := range map[string]string{
		"roadmap/project.yaml": src,
		"roadmap/README.md":    "# Roadmap\n",
		"roadmap/notes.yaml":   "not: a project\n",
		"empty/README.md":      "",
		"old.yaml":             src,
		"README.md":            "",
	} {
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
		".github/livw/projects/empty:1: the folder has no project.yaml declaring its Project",
		".github/livw/projects/old.yaml:1: a Project is declared in a folder of its own, as .github/livw/projects/old/project.yaml",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems %q\nwant %q", got, want)
	}
	if len(d.Projects) != 1 || d.Projects[0].File != ".github/livw/projects/roadmap/project.yaml" || d.Empty() {
		t.Errorf("projects %+v", d.Projects)
	}
}

func TestPlanOptions(t *testing.T) {
	f := Field{
		Name: "Status",
		Options: []Option{
			{Name: "Todo"},
			{Name: "In progress", Color: "YELLOW", Description: "Being built"},
			{Name: "Review"},
			{Name: "done"},
		},
		Remove: []string{"Stale"},
	}
	existing := []github.Option{
		{ID: "a", Name: "Done", Color: "PURPLE", Description: "Finished"},
		{ID: "b", Name: "Todo", Color: "GREEN", Description: "Not started"},
		{ID: "c", Name: "Stale", Color: "GRAY"},
		{ID: "d", Name: "Blocked", Color: "RED"},
		{ID: "e", Name: "In progress", Color: "BLUE"},
	}
	p := PlanOptions(f, existing)
	want := []github.Option{
		{ID: "b", Name: "Todo", Color: "GREEN", Description: "Not started"},
		{ID: "e", Name: "In progress", Color: "YELLOW", Description: "Being built"},
		{Name: "Review", Color: "GRAY"},
		{ID: "a", Name: "done", Color: "PURPLE", Description: "Finished"},
		{ID: "d", Name: "Blocked", Color: "RED"},
	}
	if !reflect.DeepEqual(p.Want, want) {
		t.Errorf("want %+v\n got %+v", want, p.Want)
	}
	check := func(what string, got, want []string) {
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s %q, want %q", what, got, want)
		}
	}
	check("create", p.Create, []string{`Review (color GRAY, description "")`})
	check("update", p.Update, []string{
		`In progress: color BLUE → YELLOW, description "" → "Being built"`,
		`Done: name "Done" → "done"`,
	})
	check("remove", p.Remove, []string{"Stale"})
	check("undeclared", p.Undeclared, []string{"Blocked"})
	check("order before", p.Order[0], []string{"Done", "Todo", "Blocked", "In progress"})
	check("order after", p.Order[1], []string{"Todo", "In progress", "done", "Blocked"})

	same := PlanOptions(Field{Options: []Option{{Name: "Todo"}, {Name: "Done"}}},
		[]github.Option{{ID: "1", Name: "Todo", Color: "GREEN"}, {ID: "2", Name: "Done", Color: "PURPLE"}, {ID: "3", Name: "Later"}})
	if !same.Empty() || len(same.Undeclared) != 1 {
		t.Errorf("got %+v, want nothing to change and Later kept", same)
	}
}

// fakeProjects is one user's Project behind the GraphQL API.
type fakeProjects struct {
	project github.Project
	// inputs are the inputs of every updateProjectV2Field.
	inputs []map[string]any
}

func (f *fakeProjects) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/graphql" || r.Header.Get("Authorization") != "Bearer token" {
		http.Error(w, "no", http.StatusUnauthorized)
		return
	}
	var req struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	switch {
	case strings.Contains(req.Query, "repositoryOwner"):
		if req.Variables["owner"] == "odd" {
			_, _ = w.Write([]byte(`{"data":null,"errors":[{"message":"Resource not accessible by integration"}]}`))
			return
		}
		if req.Variables["owner"] != "o" || req.Variables["number"] != float64(1) {
			_, _ = w.Write([]byte(`{"data":{"repositoryOwner":{"projectV2":null}},"errors":[{"type":"NOT_FOUND","message":"Could not resolve to a ProjectV2 with the number 2."}]}`))
			return
		}
		nodes := []any{map[string]any{}} // a field of another type
		for _, fl := range f.project.Fields {
			nodes = append(nodes, fl)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"repositoryOwner": map[string]any{
			"projectV2": map[string]any{"id": f.project.ID, "title": f.project.Title, "fields": map[string]any{"nodes": nodes}},
		}}})
	case strings.Contains(req.Query, "updateProjectV2Field"):
		input := req.Variables["input"].(map[string]any)
		f.inputs = append(f.inputs, input)
		var opts []github.Option
		data, _ := json.Marshal(input["singleSelectOptions"])
		_ = json.Unmarshal(data, &opts)
		for i := range opts {
			if opts[i].ID == "" {
				opts[i].ID = "new-" + opts[i].Name
			}
		}
		for i := range f.project.Fields {
			if f.project.Fields[i].ID == input["fieldId"] {
				f.project.Fields[i].Options = opts
			}
		}
		_, _ = w.Write([]byte(`{"data":{"updateProjectV2Field":{"clientMutationId":null}}}`))
	default:
		http.Error(w, "unknown query", http.StatusBadRequest)
	}
}

func TestApplyProject(t *testing.T) {
	f := &fakeProjects{project: github.Project{ID: "P", Title: "Roadmap", Fields: []github.SelectField{{
		ID: "F", Name: "Status", Options: []github.Option{
			{ID: "x1", Name: "Done", Color: "PURPLE", Description: "Finished"},
			{ID: "x2", Name: "Todo", Color: "GREEN"},
			{ID: "x3", Name: "Blocked", Color: "RED"},
		},
	}}}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	gh := &github.Client{BaseURL: srv.URL, Token: "token", HTTP: srv.Client()}
	d := Project{File: "p.yaml", Owner: "o", Number: 1, Fields: []Field{{Name: "Status", Options: []Option{
		{Name: "Todo"}, {Name: "Doing", Color: "YELLOW", Description: "Being built"}, {Name: "Done"},
	}}}}

	var out strings.Builder
	if err := ApplyProject(&out, gh, d, true); err != nil {
		t.Fatal(err)
	}
	if len(f.inputs) > 0 {
		t.Errorf("a dry run wrote %v", f.inputs)
	}
	for _, want := range []string{
		`Project "Roadmap" (o/1) from p.yaml:`,
		`Status: would create option Doing (color YELLOW, description "Being built")`,
		"Status: would change the order Done, Todo, Blocked → Todo, Done, Blocked",
		"Status: not declared, kept after the declared options: Blocked",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("dry run says\n%s\nwant %q", out.String(), want)
		}
	}

	if err := ApplyProject(&strings.Builder{}, gh, d, false); err != nil {
		t.Fatal(err)
	}
	if len(f.inputs) != 1 {
		t.Fatalf("%d mutations, want 1", len(f.inputs))
	}
	got, _ := json.Marshal(f.inputs[0])
	want := `{"fieldId":"F","singleSelectOptions":[` +
		`{"color":"GREEN","description":"","id":"x2","name":"Todo"},` +
		`{"color":"YELLOW","description":"Being built","name":"Doing"},` +
		`{"color":"PURPLE","description":"Finished","id":"x1","name":"Done"},` +
		`{"color":"RED","description":"","id":"x3","name":"Blocked"}]}`
	if string(got) != want {
		t.Errorf("input\n%s\nwant\n%s", got, want)
	}

	out.Reset()
	if err := ApplyProject(&out, gh, d, false); err != nil {
		t.Fatal(err)
	}
	if len(f.inputs) != 1 || !strings.Contains(out.String(), "Status: every declared option is up to date") {
		t.Errorf("second apply wrote %d times and says %q", len(f.inputs), out.String())
	}

	d.Fields[0].Name = "Phase"
	if err := ApplyProject(&strings.Builder{}, gh, d, true); err == nil || !strings.Contains(err.Error(), `no single-select field "Phase"`) {
		t.Errorf("got %v, want the missing field", err)
	}
}

func TestApplyProjectUnreachable(t *testing.T) {
	srv := httptest.NewServer(&fakeProjects{})
	defer srv.Close()
	for name, c := range map[string]struct {
		token string
		d     Project
	}{
		"not found":     {"token", Project{Owner: "o", Number: 2}},
		"untyped error": {"token", Project{Owner: "odd", Number: 1}},
		"401":           {"other", Project{Owner: "o", Number: 1}},
	} {
		gh := &github.Client{BaseURL: srv.URL, Token: c.token, HTTP: srv.Client()}
		if err := ApplyProject(&strings.Builder{}, gh, c.d, true); !errors.Is(err, github.ErrUnreachable) {
			t.Errorf("%s: got %v, want ErrUnreachable", name, err)
		}
	}
}

// from names the options an item moves to one from. It is optional, and the
// options it names are the field's own, written as the field declares them.
func TestParseProjectFrom(t *testing.T) {
	p, problems := ParseProject("p.yaml", []byte(`owner: o
number: 1
fields:
  Status:
    options:
      - name: Todo
      - name: Doing
        from: [todo]
      - name: Done
        from: [Doing, Gone, Done, Doing]
      - name: Later
        from: Todo
`))
	var got []string
	for _, p := range problems {
		got = append(got, p.String())
	}
	want := []string{
		`p.yaml:12: from is a list of the options an item is moved from`,
		`p.yaml:9: option "Done" is moved to from "Gone", which field Status does not declare`,
		`p.yaml:9: option "Done" is moved to from itself`,
		`p.yaml:9: option "Done" names "Doing" in from twice`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	f, _ := p.Status()
	if !f.Flows() {
		t.Error("a field with from does not flow")
	}
	var from []string
	for _, o := range f.Options {
		from = append(from, o.Name+"<"+strings.Join(o.From, ","))
	}
	if want := []string{"Todo<", "Doing<Todo", "Done<Doing", "Later<"}; !reflect.DeepEqual(from, want) {
		t.Errorf("from %q, want %q", from, want)
	}
	plain, _ := ParseProject("p.yaml", []byte("owner: o\nnumber: 1\nfields:\n  Status:\n    options: [{name: A}, {name: B}]\n"))
	if f, _ := plain.Status(); f.Flows() {
		t.Error("a field without from flows")
	}
}
