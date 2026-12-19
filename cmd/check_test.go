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
