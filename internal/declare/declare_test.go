package declare

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/boykush/livw/internal/github"
)

func TestLoadWithoutFile(t *testing.T) {
	d, problems, err := Load(t.TempDir())
	if err != nil || len(problems) > 0 || d.HasLabels || d.Labels != nil {
		t.Fatalf("got %+v, %v, %v; want nothing declared", d, problems, err)
	}
}

func TestLoad(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, Dir), 0o755); err != nil {
		t.Fatal(err)
	}
	src := "- name: triage\n  color: \"#FBCA04\"\n  description: Not read yet\n- name: ready\n"
	if err := os.WriteFile(filepath.Join(root, LabelsFile), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	d, problems, err := Load(root)
	if err != nil || len(problems) > 0 {
		t.Fatal(problems, err)
	}
	want := []Label{
		{Name: "triage", Color: "fbca04", Description: "Not read yet", Line: 1},
		{Name: "ready", Color: DefaultColor, Line: 4},
	}
	if !d.HasLabels || !slices.Equal(d.Labels, want) {
		t.Errorf("got %+v, want %+v", d.Labels, want)
	}
}

func TestParseLabelsProblems(t *testing.T) {
	for src, want := range map[string]string{
		"name: triage\n":                           "not a list of labels",
		"- triage\n":                               "a label is a mapping",
		"- name: triage\n  colour: fbca04\n":       `unknown key "colour"`,
		"- color: fbca04\n":                        "a label needs a name",
		"- name: \" \"\n":                          "a label needs a name",
		"- name: triage\n- name: Triage\n":         `label "Triage" is declared again, first at line 1`,
		"- name: triage\n  color: red\n":           `color "red" is not six hex digits`,
		"- name: triage\n  color: #fbca04\n":       `color "" is not six hex digits`,
		"- name: triage\n  description: [a, b]\n":  "description is not text",
		"- name: [triage]\n":                       "name is not text",
		"- name: triage\n  color: fbca0\n":         `color "fbca0"`,
		"- name: triage\n- {name: ready, x: y}\n":  `unknown key "x"`,
		"- name: triage\n  description: \"ok\"\n:": "",
	} {
		_, problems := ParseLabels("labels.yaml", []byte(src))
		if want == "" {
			if len(problems) == 0 {
				t.Errorf("%q: no problem reported", src)
			}
			continue
		}
		if len(problems) != 1 || !strings.Contains(problems[0].Message, want) {
			t.Errorf("%q: got %v, want one with %q", src, problems, want)
		}
	}
}

func TestParseLabelsEmpty(t *testing.T) {
	for _, src := range []string{"", "# nothing yet\n", "[]\n"} {
		if labels, problems := ParseLabels("labels.yaml", []byte(src)); len(labels) > 0 || len(problems) > 0 {
			t.Errorf("%q: got %v, %v", src, labels, problems)
		}
	}
}

func TestDiff(t *testing.T) {
	declared := []Label{
		{Name: "triage", Color: "fbca04", Description: "Not read yet"},
		{Name: "ready", Color: "c2e0c6"},
		{Name: "Bug", Color: "d73a4a", Description: "Broken"},
		{Name: "new", Color: DefaultColor},
	}
	existing := []Label{
		{Name: "triage", Color: "FBCA04", Description: "Not read yet"}, // the same
		{Name: "ready", Color: "ededed", Description: "old"},
		{Name: "bug", Color: "d73a4a", Description: "Broken"},
		{Name: "wontfix", Color: "ffffff"},
	}
	p := Diff(declared, existing)
	if len(p.Create) != 1 || p.Create[0].Name != "new" {
		t.Errorf("create %v, want new", p.Create)
	}
	if len(p.Update) != 2 || p.Update[0].Name != "ready" || p.Update[1].Name != "bug" {
		t.Fatalf("update %v, want ready and bug", p.Update)
	}
	if got := p.Update[0].Changes(); !slices.Equal(got, []string{"color ededed → c2e0c6", `description "old" → ""`}) {
		t.Errorf("ready changes %v", got)
	}
	if got := p.Update[1].Changes(); !slices.Equal(got, []string{`name "bug" → "Bug"`}) {
		t.Errorf("bug changes %v", got)
	}
	if !slices.Equal(p.Undeclared, []string{"wontfix"}) {
		t.Errorf("undeclared %v, want wontfix", p.Undeclared)
	}
}

// fake is a repository's labels behind the REST API.
type fake struct {
	labels []github.Label
	calls  []string
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.calls = append(f.calls, r.Method+" "+r.URL.EscapedPath())
	if r.Header.Get("Authorization") != "Bearer token" {
		http.Error(w, "no token", http.StatusUnauthorized)
		return
	}
	switch {
	case r.Method == "GET" && r.URL.Path == "/repos/o/r/labels":
		per, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		start := min((page-1)*per, len(f.labels))
		_ = json.NewEncoder(w).Encode(f.labels[start:min(start+per, len(f.labels))])
	case r.Method == "POST" && r.URL.Path == "/repos/o/r/labels":
		var l github.Label
		_ = json.NewDecoder(r.Body).Decode(&l)
		f.labels = append(f.labels, l)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("{}"))
	case r.Method == "PATCH" && strings.HasPrefix(r.URL.Path, "/repos/o/r/labels/"):
		name := strings.TrimPrefix(r.URL.Path, "/repos/o/r/labels/")
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		for i, l := range f.labels {
			if l.Name == name {
				f.labels[i] = github.Label{Name: body["new_name"], Color: body["color"], Description: body["description"]}
			}
		}
		_, _ = w.Write([]byte("{}"))
	default:
		http.NotFound(w, r)
	}
}

func TestApplyLabels(t *testing.T) {
	f := &fake{labels: []github.Label{
		{Name: "triage", Color: "fbca04", Description: "Not read yet"},
		{Name: "release/merged", Color: "ededed"},
		{Name: "wontfix", Color: "ffffff"},
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	gh := &github.Client{BaseURL: srv.URL, Token: "token", Repo: "o/r", HTTP: srv.Client(), PerPage: 2}
	declared := []Label{
		{Name: "triage", Color: "fbca04", Description: "Not read yet"},
		{Name: "release/merged", Color: "6f42c1", Description: "Merged"},
		{Name: "release/staging", Color: "fbca04"},
	}
	before := slices.Clone(f.labels)

	var out strings.Builder
	if _, err := ApplyLabels(&out, gh, declared, true); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.labels, before) {
		t.Errorf("a dry run changed the labels: %v", f.labels)
	}
	for _, want := range []string{
		`would create release/staging (color fbca04, description "")`,
		`would update release/merged: color ededed → 6f42c1, description "" → "Merged"`,
		"not declared, left as it is: wontfix",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("dry run says\n%s\nwant %q", out.String(), want)
		}
	}

	f.calls = nil
	out.Reset()
	if _, err := ApplyLabels(&out, gh, declared, false); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(f.calls, "PATCH /repos/o/r/labels/release%2Fmerged") {
		t.Errorf("calls %v: want the name escaped in the path", f.calls)
	}
	want := []github.Label{
		{Name: "triage", Color: "fbca04", Description: "Not read yet"},
		{Name: "release/merged", Color: "6f42c1", Description: "Merged"},
		{Name: "wontfix", Color: "ffffff"},
		{Name: "release/staging", Color: "fbca04"},
	}
	if !slices.Equal(f.labels, want) {
		t.Errorf("labels %v, want %v", f.labels, want)
	}

	out.Reset()
	if _, err := ApplyLabels(&out, gh, declared, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "every declared label is up to date") {
		t.Errorf("second apply says %q", out.String())
	}
}

func TestApplyLabelsReportsErrors(t *testing.T) {
	srv := httptest.NewServer(&fake{})
	defer srv.Close()
	gh := &github.Client{BaseURL: srv.URL, Repo: "o/r", HTTP: srv.Client()}
	_, err := ApplyLabels(&strings.Builder{}, gh, nil, true)
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("got %v, want the status", err)
	}
}
