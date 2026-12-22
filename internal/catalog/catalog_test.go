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
		`gh issue close --reason "not planned" -c bye`:                                                    {{Kind: "close", Reason: "not_planned"}, {Kind: "comment"}},
		`gh issue comment --edit-last --create-if-none`:                                                   {{Kind: "edit-comment"}},
		`gh issue list --label needs-info --search "x"`:                                                   {{Kind: "read", Arg: "needs-info"}},
		`gh api repos/{owner}/{repo}/issues/$N/labels -f labels[]=a -f labels[]=b`:                        {{Kind: "label", Arg: "a"}, {Kind: "label", Arg: "b"}},
		`gh api -X PATCH repos/${{ github.repository }}/issues/1 -f state=closed`:                         {{Kind: "close"}},
		`gh api -X PATCH repos/o/r/issues/1 -f state=closed -f state_reason=not_planned`:                  {{Kind: "close", Reason: "not_planned"}},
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

// A close says why it closes the issue: as gh writes it, and as GitHub gives a
// close that names no reason. One known only at run time stays unknown.
func TestCloseReason(t *testing.T) {
	for text, want := range map[string]string{
		`gh issue close 1`:                                                             "completed",
		`gh issue close 1 --reason completed`:                                          "completed",
		`gh issue close 1 -r "not planned"`:                                            "not_planned",
		`gh issue close 1 --reason=duplicate`:                                          "duplicate",
		`gh issue close 1 --duplicate-of 2`:                                            "duplicate",
		`gh issue close 1 --reason "$REASON"`:                                          "",
		`gh api -X PATCH repos/o/r/issues/1 -f state=closed`:                           "",
		`gh api -X PATCH repos/o/r/issues/1 -f state=closed -f state_reason=completed`: "completed",
	} {
		op, err := catalog.Parse(text)
		if err != nil {
			t.Errorf("%s: %v", text, err)
		} else if got := op.Effects[0].Reason; got != want {
			t.Errorf("%s: reason %q, want %q", text, got, want)
		}
	}
}

// Each mutation about issues and Projects is read as what it does to an issue.
func TestMutations(t *testing.T) {
	for text, want := range map[string][]catalog.Effect{
		`graphql deleteProjectV2Item project=p`:               {{Kind: "project", Arg: "p"}},
		`graphql archiveProjectV2Item project=p`:              {{Kind: "project", Arg: "p"}},
		`graphql unarchiveProjectV2Item project=p`:            {{Kind: "project", Arg: "p"}},
		`graphql updateProjectV2ItemPosition project=p`:       {{Kind: "project", Arg: "p"}},
		`graphql updateProjectV2ItemPosition`:                 {{Kind: "project"}},
		`graphql clearProjectV2ItemFieldValue project=p`:      {{Kind: "project", Arg: "p"}},
		`graphql setIssueFieldValue`:                          {{Kind: "field"}},
		`graphql createIssueFieldValue`:                       {{Kind: "field"}},
		`graphql updateIssueFieldValue`:                       {{Kind: "field"}},
		`graphql deleteIssueFieldValue`:                       {{Kind: "unfield"}},
		`graphql replaceActorsForAssignable assignee=octocat`: {{Kind: "assign", Arg: "octocat"}},
		`graphql replaceActorsForAssignable`:                  {{Kind: "assign"}},
		`graphql reprioritizeSubIssue`:                        {{Kind: "relate"}},
		`graphql unmarkIssueAsDuplicate`:                      {{Kind: "relate"}},
	} {
		op, err := catalog.Parse(text)
		if err != nil {
			t.Errorf("%s: %v", text, err)
		} else if !slices.Equal(op.Effects, want) {
			t.Errorf("%s: got %v, want %v", text, op.Effects, want)
		}
	}
	// Clearing a field sets no option, so it takes none.
	for _, text := range []string{
		"graphql clearProjectV2ItemFieldValue project=p field=Status option=Todo",
		"graphql setIssueFieldValue project=p",
	} {
		if op, err := catalog.Parse(text); err == nil {
			t.Errorf("%q was read as %v", text, op)
		}
	}
	if got := catalog.Mutations(`mutation { replaceActorsForAssignable(input: $i) { clientMutationId } deleteProjectV2Item(input: $j) { x } }`); !slices.Equal(got, []string{"replaceActorsForAssignable", "deleteProjectV2Item"}) {
		t.Errorf("found %v", got)
	}
}

// The items of a Project, an organization's or a user's, are named by the
// Project's owner and number, as gh project names them.
func TestProjectItemsAPI(t *testing.T) {
	for text, want := range map[string]catalog.Operation{
		`gh api orgs/acme/projectsV2/3/items -f type=Issue -F id=$ID`:                                   {Name: "POST /orgs/{org}/projectsV2/{project_number}/items", Owner: "acme", Effects: []catalog.Effect{{Kind: "project", Arg: "3"}}},
		`gh api /users/octocat/projectsV2/1/items -f type=Issue -F id=1`:                                {Name: "POST /users/{username}/projectsV2/{project_number}/items", Owner: "octocat", Effects: []catalog.Effect{{Kind: "project", Arg: "1"}}},
		`gh api -X PATCH orgs/acme/projectsV2/3/items/$ITEM -F 'fields[][id]=1' -f 'fields[][value]=x'`: {Name: "PATCH /orgs/{org}/projectsV2/{project_number}/items/{item_id}", Owner: "acme", Effects: []catalog.Effect{{Kind: "project", Arg: "3"}}},
		`gh api -X PATCH users/octocat/projectsV2/1/items/9 -f field=Status -f value="In progress"`:     {Name: "PATCH /users/{username}/projectsV2/{project_number}/items/{item_id}", Owner: "octocat", Field: "Status", Effects: []catalog.Effect{{Kind: "project", Arg: "1"}, {Kind: "option", Arg: "In progress"}}},
		`gh api -X DELETE orgs/acme/projectsV2/3/items/$ITEM`:                                           {Name: "DELETE /orgs/{org}/projectsV2/{project_number}/items/{item_id}", Owner: "acme", Effects: []catalog.Effect{{Kind: "project", Arg: "3"}}},
		`gh api -X DELETE /users/octocat/projectsV2/1/items/9`:                                          {Name: "DELETE /users/{username}/projectsV2/{project_number}/items/{item_id}", Owner: "octocat", Effects: []catalog.Effect{{Kind: "project", Arg: "1"}}},
		// A look at what a Project holds is a look at issues, as a GET of /repos/ is.
		`gh api orgs/acme/projectsV2/3/items`:       {Name: "GET /orgs/{org}/projectsV2/{project_number}/items", Owner: "acme", Effects: []catalog.Effect{{Kind: "read"}}},
		`gh api users/octocat/projectsV2/1/items/9`: {Name: "GET /users/{username}/projectsV2/{project_number}/items/{item_id}", Owner: "octocat", Effects: []catalog.Effect{{Kind: "read"}}},
	} {
		op, err := catalog.Parse(text)
		want.Surface = catalog.REST
		if err != nil {
			t.Errorf("%s: %v", text, err)
		} else if op.Name != want.Name || op.Owner != want.Owner || op.Field != want.Field || !slices.Equal(op.Effects, want.Effects) {
			t.Errorf("%s: got %+v, want %+v", text, op, want)
		}
	}
	if op, err := catalog.Parse(`gh api -X PATCH orgs/acme/projectsV2/3/items/1 -f field=Status`); err == nil {
		t.Errorf("a field with no value was read as %v", op)
	}
	// The rest of a Project is no business of livw's: a script calling it passes.
	for _, text := range []string{
		"gh api orgs/acme/projectsV2/3/fields",
		"gh api -X POST orgs/acme/projectsV2/3/views -f name=Board",
		"gh api -X POST orgs/acme/projectsV2/3/drafts -f title=x",
		"gh api orgs/acme/projectsV2/3",
		"gh api -X PUT orgs/acme/projectsV2/3/items/1",
		"gh api -X POST orgs/acme/projectsV2/3/items/1",
		"gh api -X POST repos/{owner}/{repo}/dispatches -f event_type=deploy",
		"gh api -X POST repos/{owner}/{repo}/actions/workflows/release.yml/dispatches -f ref=main",
	} {
		if op, ok, err := catalog.ParseCommand(strings.Fields(text)); ok || err != nil {
			t.Errorf("%s: read as %v, %v", text, op, err)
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
