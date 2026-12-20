package cmd

import (
	"slices"
	"testing"

	"github.com/boykush/livw/internal/codeowners"
	"github.com/boykush/livw/internal/declare"
	"github.com/boykush/livw/internal/workflow"
)

func TestCheckLabels(t *testing.T) {
	src := `on:
  issues:
    types: [labeled]
jobs:
  j:
    if: github.event.label.name == 'Triage'
    runs-on: ubuntu-latest
    steps:
      - run: |
          # livw: Readies it.
          gh issue edit "$N" --add-label ready --remove-label triage
`
	w, problems := workflow.Parse(".github/workflows/w.yml", []byte(src))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	declared := []declare.Label{{Name: "triage", Line: 1}, {Name: "spare", Line: 3}}
	missing, unused := checkLabels([]*workflow.Workflow{w}, declared)
	var got []string
	for _, p := range missing {
		got = append(got, p.String())
	}
	want := []string{`.github/workflows/w.yml:11: label "ready" is not declared in .github/livw/labels.yaml`}
	if !slices.Equal(got, want) {
		t.Errorf("missing %v, want %v", got, want)
	}
	if want := []string{`.github/livw/labels.yaml:3: note: no workflow uses label "spare"`}; !slices.Equal(unused, want) {
		t.Errorf("unused %v, want %v", unused, want)
	}
}

func TestCheckOwners(t *testing.T) {
	f := codeowners.Parse([]byte("* @a\n!/b/ @b\n/docs/ @c\n/cmd/ @d\n"))
	f.Path = ".github/CODEOWNERS"
	got := checkOwners(f, []string{"README.md", "cmd/check.go"})
	want := []string{
		".github/CODEOWNERS:2: note: GitHub skips this line: negation with ! is not supported",
		`.github/CODEOWNERS:3: note: pattern "/docs/" matches no file`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// What the declarations do not name yet is no failure: a Project, a field or
// an option is declared a part at a time. A value known only when the workflow
// runs is, as livw reads the Status from it.
func TestCheckOptions(t *testing.T) {
	src := `on:
  issues:
    types: [assigned]
jobs:
  j:
    runs-on: ubuntu-latest
    steps:
      - run: |
          # livw[graphql updateProjectV2ItemFieldValue project=roadmap field=Status option="In progress"]: Shows who is on what.
          gh api graphql -f query=x
          # livw[graphql updateProjectV2ItemFieldValue project=roadmap field=Status option=Shipped]: Shows it is done.
          gh api graphql -f query=x
          # livw[graphql updateProjectV2ItemFieldValue project=roadmap field=Phase option=Todo]: Phases it.
          gh api graphql -f query=x
          # livw[graphql updateProjectV2ItemFieldValue project=elsewhere field=Status option=Todo]: Plans it elsewhere.
          gh api graphql -f query=x
          # livw: Plans it by number.
          gh project item-edit 1 --owner o --url "$U" --field Status --value Doing
          # livw: Plans it on another Project.
          gh project item-edit 2 --owner o --url "$U" --field Status --value Todo
          # livw: Moves it on.
          gh project item-edit 1 --owner o --url "$U" --field Status --value "$NEXT"
`
	w, problems := workflow.Parse(".github/workflows/w.yml", []byte(src))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	p, found := declare.ParseProject(".github/livw/projects/roadmap/project.yaml", []byte(`owner: o
number: 1
fields:
  Status:
    options: [{name: Todo}, {name: In progress}]
`))
	if len(found) > 0 {
		t.Fatal(found)
	}
	p.Name = "roadmap"
	var got []string
	for _, p := range checkOptions([]*workflow.Workflow{w}, []declare.Project{p}) {
		got = append(got, p.String())
	}
	want := []string{
		`.github/workflows/w.yml:22: project "1", field "Status" and option "$NEXT" are to be written out, as livw reads the Status from them`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	// Without a declared Project, nothing is checked against one.
	if got := checkOptions([]*workflow.Workflow{w}, nil); len(got) > 0 {
		t.Errorf("undeclared: got %q", got)
	}
}
