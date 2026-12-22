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
	for _, lang := range []i18n.Lang{i18n.English, i18n.Japanese} {
		for _, k := range catalog.Kinds {
			spec := catalog.SpecOf(k)
			if spec.Tone == "" {
				t.Errorf("%s has no tone", k)
			}
			i18n.T(lang, "kind."+string(k))
			if event, typ, ok := strings.Cut(spec.Event, "."); ok && !slices.Contains(catalog.Events[event], typ) {
				t.Errorf("%s raises %s, which GitHub does not", k, spec.Event)
			}
		}
		for event, types := range catalog.Events {
			names := []string{event}
			if len(types) > 0 {
				names = []string{event + ".*"}
			}
			for _, typ := range types {
				names = append(names, event+"."+typ)
			}
			for _, name := range names {
				if i18n.Event(lang, name) == name {
					t.Errorf("%s: no words for %s", lang, name)
				}
			}
		}
		i18n.T(lang, "dispatch.named", "deploy")
	}
}

// Every event GitHub starts a workflow on is known, with its activity types:
// those an event has none of start the workflow alone.
func TestEveryEventIsKnown(t *testing.T) {
	for event, types := range map[string][]string{
		"branch_protection_rule":      {"created", "edited", "deleted"},
		"check_run":                   {"created", "rerequested", "completed", "requested_action"},
		"check_suite":                 {"completed"},
		"discussion":                  {"created", "edited", "deleted", "transferred", "pinned", "unpinned", "labeled", "unlabeled", "locked", "unlocked", "category_changed", "answered", "unanswered"},
		"discussion_comment":          {"created", "edited", "deleted"},
		"label":                       {"created", "edited", "deleted"},
		"merge_group":                 {"checks_requested"},
		"milestone":                   {"created", "closed", "opened", "edited", "deleted"},
		"pull_request_review":         {"submitted", "edited", "dismissed"},
		"pull_request_review_comment": {"created", "edited", "deleted"},
		"pull_request_target":         catalog.Events["pull_request"],
		"registry_package":            {"published", "updated"},
		"release":                     {"published", "unpublished", "created", "edited", "deleted", "prereleased", "released"},
		"watch":                       {"started"},
		"workflow_run":                {"requested", "in_progress", "completed"},
	} {
		if got := catalog.Events[event]; !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(types))) {
			t.Errorf("%s: %v, want %v", event, got, types)
		}
	}
	for _, event := range []string{
		"create", "delete", "deployment", "deployment_status", "fork", "gollum", "image_version", "page_build",
		"public", "push", "schedule", "status", "workflow_call", "workflow_dispatch", "repository_dispatch",
	} {
		if types, ok := catalog.Events[event]; !ok || len(types) > 0 {
			t.Errorf("%s: %v, %v", event, types, ok)
		}
	}
	for event, want := range map[string][]string{
		"pull_request":        {"opened", "synchronize", "reopened"},
		"pull_request_target": {"opened", "synchronize", "reopened"},
		"release":             {"*"},
		"push":                nil,
	} {
		if got := catalog.TypesOf(event, nil); !slices.Equal(got, want) {
			t.Errorf("%s with no types starts on %v, want %v", event, got, want)
		}
	}
}

// A machine raises a check or a status, so no person is drawn raising it.
func TestPeopleRaiseWhatTheyDo(t *testing.T) {
	for event, want := range map[string]bool{
		"issues.opened": true, "issue_comment.created": true, "pull_request.closed": true, "release.published": true,
		"check_run.completed": false, "status": false, "schedule": false, "workflow_run.completed": false,
	} {
		if catalog.ByPeople(event) != want {
			t.Errorf("%s: people %v", event, !want)
		}
	}
}

func TestTheFieldAnOptionSets(t *testing.T) {
	op, err := catalog.Parse("graphql updateProjectV2ItemFieldValue project=p field=Status option=Todo")
	if err != nil || op.Field != catalog.StatusField || op.Arg(catalog.Option) != "Todo" || op.Arg(catalog.Project) != "p" {
		t.Errorf("got %+v, %v", op, err)
	}
}
