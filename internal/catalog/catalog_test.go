package catalog_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/boykush/livw/internal/catalog"
	"github.com/boykush/livw/internal/i18n"
)

func TestParse(t *testing.T) {
	for text, want := range map[string][]catalog.Effect{
		`gh issue create --label bug,triage -t "a b"`:                                                     {{Kind: "open"}, {Kind: "label", Arg: "bug"}, {Kind: "label", Arg: "triage"}},
		`gh issue edit "$N" --add-label=ready --remove-label triage`:                                      {{Kind: "label", Arg: "ready"}, {Kind: "unlabel", Arg: "triage"}},
		`gh issue close --reason "not planned" -c bye`:                                                    {{Kind: "close"}, {Kind: "comment"}},
		`gh issue comment --edit-last --create-if-none`:                                                   {{Kind: "edit-comment"}},
		`gh issue list --label needs-info --search "x"`:                                                   {{Kind: "read", Arg: "needs-info"}},
		`gh api repos/{owner}/{repo}/issues/$N/labels -f labels[]=a -f labels[]=b`:                        {{Kind: "label", Arg: "a"}, {Kind: "label", Arg: "b"}},
		`gh api -X PATCH repos/${{ github.repository }}/issues/1 -f state=closed`:                         {{Kind: "close"}},
		`gh api -X DELETE /repos/$GITHUB_REPOSITORY/issues/1/labels/triage`:                               {{Kind: "unlabel", Arg: "triage"}},
		`gh api /repos/o/r/issues`:                                                                        {{Kind: "read"}},
		`graphql addLabelsToLabelable label=bug`:                                                          {{Kind: "label", Arg: "bug"}},
		`gh project item-add 1 --owner boykush-org --url "$URL" --format json -q .id`:                     {{Kind: "project", Arg: "1"}},
		`gh project item-edit --id "$I" --project-id "$P" --field-id "$F" --single-select-option-id "$O"`: {{Kind: "project"}},
		`gh project item-edit 1 --owner o --url "$URL" --field Status --value Todo`:                       {{Kind: "project", Arg: "1"}, {Kind: "option", Arg: "Todo"}},
		`gh project item-archive "$N" --owner=o --id x --undo`:                                            {{Kind: "project", Arg: "$N"}},
		`graphql addSubIssue`: {{Kind: "relate"}},
		`graphql updateProjectV2ItemFieldValue project=p field=Phase option="In review"`: {{Kind: "project", Arg: "p"}, {Kind: "option", Arg: "In review"}},
	} {
		op, err := catalog.Parse(text)
		if err != nil {
			t.Errorf("%s: %v", text, err)
		} else if !slices.Equal(op.Effects, want) {
			t.Errorf("%s: got %v, want %v", text, op.Effects, want)
		}
	}
}

func TestParseRefusesWhatItDoesNotKnow(t *testing.T) {
	for _, text := range []string{
		"", "label the issue", "gh issue frob", "gh issue edit", "gh issue edit --add-lable x", "gh issue close --reason",
		"gh api -X POST repos/{owner}/{repo}/pulls", "gh api -X PATCH repos/o/r/issues/1", "gh api -X PATCH repos/o/r/issues/1 -f state=done",
		"graphql frobIssue", "gh project item-add 1 --frob", "gh project list", "graphql closeIssue label=x", `gh issue close "`,
		"graphql updateProjectV2ItemFieldValue project=p option=Todo", "graphql addProjectV2ItemById project=p field=Status option=Todo",
	} {
		if op, err := catalog.Parse(text); err == nil {
			t.Errorf("%q was read as %v", text, op)
		}
	}
}

// A kind or an event with no words or colour would break a site, not this test.
func TestEveryKindCanBeDrawn(t *testing.T) {
	for _, k := range catalog.Kinds {
		spec := catalog.SpecOf(k)
		if spec.Tone == "" {
			t.Errorf("%s has no tone", k)
		}
		i18n.T(i18n.English, "kind."+string(k))
		if event, typ, ok := strings.Cut(spec.Event, "."); ok && !slices.Contains(catalog.Events[event], typ) {
			t.Errorf("%s raises %s, which GitHub does not", k, spec.Event)
		}
	}
	for event, types := range catalog.Events {
		for _, typ := range types {
			if name := event + "." + typ; i18n.Event(i18n.English, name) == name {
				t.Errorf("no words for %s", name)
			}
		}
	}
}

func TestTheFieldAnOptionSets(t *testing.T) {
	op, err := catalog.Parse("graphql updateProjectV2ItemFieldValue project=p field=Status option=Todo")
	if err != nil || op.Field != catalog.StatusField || op.Arg(catalog.Option) != "Todo" || op.Arg(catalog.Project) != "p" {
		t.Errorf("got %+v, %v", op, err)
	}
}
