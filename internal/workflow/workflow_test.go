package workflow

import (
	"strings"
	"testing"

	"github.com/boykush/livw/internal/catalog"
)

const sample = `# Why this rule
# exists.
name: Sample
on:
  issues:
    types: [opened]
env:
  GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
jobs:
  a:
    runs-on: ubuntu-latest
    steps:
      - name: one
        run: |
          echo hi
          # livw: gh issue edit --add-label triage
          # First line,
          # second line.
          gh issue edit 1 --add-label triage
      - name: two
        env:
          GH_TOKEN: ${{ steps.app.outputs.token }}
        run: |
          gh issue view 1
          gh issue close 1
      # livw: graphql addProjectV2ItemById project=Roadmap
      # Keeps the roadmap whole.
      - uses: actions/add-to-project@v1
        with:
          github-token: ${{ secrets.PAT }}
      - uses: actions/github-script@v8
        with:
          script: |
            // livw: gh issue comment
            await github.rest.issues.createComment({});
`

func TestParse(t *testing.T) {
	w, problems := Parse(".github/workflows/sample.yml", []byte(sample))
	if w.Purpose != "Why this rule exists." || w.Key != "sample" {
		t.Errorf("got %q, %q", w.Purpose, w.Key)
	}
	steps := w.Jobs[0].Steps
	a := steps[0].Actions[0]
	if a.Purpose != "First line, second line." {
		t.Errorf("purpose %q", a.Purpose)
	}
	lines := strings.Split(sample, "\n")
	for _, s := range steps {
		for _, a := range s.Actions {
			if !strings.Contains(lines[a.Line-1], "livw: "+a.Raw) {
				t.Errorf("%q is not on line %d", a.Raw, a.Line)
			}
		}
	}
	for i, want := range []Token{TokenActions, TokenOther, TokenOther, TokenActions} {
		if steps[i].Token != want {
			t.Errorf("step %d acts with %s, want %s", i, steps[i].Token, want)
		}
	}
	if k := steps[2].Actions[0].Op.Effects[0].Kind; k != catalog.Project {
		t.Errorf("an action with no script: got %s", k)
	}
	if len(problems) != 2 {
		t.Fatalf("problems: %v", problems)
	}
	for i, want := range []string{"runs `gh issue close`", "names `gh issue comment`"} {
		if !strings.Contains(problems[i].Message, want) || problems[i].Fatal {
			t.Errorf("got %v, want %s", problems[i], want)
		}
	}
}

func TestUnreadableAnnotationIsFatal(t *testing.T) {
	src := strings.Replace(sample, "livw: gh issue edit", "livw: gh issue frob", 1)
	_, problems := Parse("x.yml", []byte(src))
	if !problems[0].Fatal || problems[0].Line != 16 {
		t.Errorf("got %+v", problems[0])
	}
}

func TestJoinJapaneseWithoutSpaces(t *testing.T) {
	if got := join("報告者の", "返事を待つ"); got != "報告者の返事を待つ" {
		t.Error(got)
	}
}
