// Package catalog is the closed set of GitHub operations and events livw knows.
// A site is drawn from these types alone, so an operation that is not here is an
// error in the workflow's annotation, never a box with free text in it.
package catalog

import "strings"

// Kind is one thing an operation does to an issue.
type Kind string

const (
	Open          Kind = "open"
	Close         Kind = "close"
	Reopen        Kind = "reopen"
	Label         Kind = "label"
	Unlabel       Kind = "unlabel"
	Assign        Kind = "assign"
	Unassign      Kind = "unassign"
	Comment       Kind = "comment"
	EditComment   Kind = "edit-comment"
	DeleteComment Kind = "delete-comment"
	Edit          Kind = "edit"
	Milestone     Kind = "milestone"
	Demilestone   Kind = "demilestone"
	Type          Kind = "type"
	Untype        Kind = "untype"
	Lock          Kind = "lock"
	Unlock        Kind = "unlock"
	Pin           Kind = "pin"
	Unpin         Kind = "unpin"
	Transfer      Kind = "transfer"
	Delete        Kind = "delete"
	Field         Kind = "field"
	Unfield       Kind = "unfield"
	Relate        Kind = "relate"
	Project       Kind = "project"
	Option        Kind = "option"
	Branch        Kind = "branch"
	Read          Kind = "read"
)

// Tone is the colour a kind is drawn in.
type Tone string

const (
	Green  Tone = "green"
	Purple Tone = "purple"
	Blue   Tone = "blue"
	Amber  Tone = "amber"
	Gray   Tone = "gray"
	Red    Tone = "red"
)

// Spec is what the site needs to know of a kind.
type Spec struct {
	// Event is the workflow event GitHub raises for it, empty when there is none
	// a workflow can start on.
	Event string
	Tone  Tone
	// State marks what an issue is left in, as opposed to what merely happened to
	// it. A state is drawn even when no workflow picks it up.
	State bool
}

// Kinds describes every kind, in the order the filter offers them.
var Kinds = []Kind{
	Open, Label, Unlabel, Assign, Unassign, Comment, EditComment, DeleteComment,
	Edit, Type, Untype, Milestone, Demilestone, Field, Unfield, Relate, Project, Option, Branch,
	Pin, Unpin, Lock, Unlock, Transfer, Reopen, Close, Delete, Read,
}

var specs = map[Kind]Spec{
	Open:          {"issues.opened", Green, true},
	Close:         {"issues.closed", Purple, true},
	Reopen:        {"issues.reopened", Green, true},
	Label:         {"issues.labeled", Blue, true},
	Unlabel:       {"issues.unlabeled", Gray, false},
	Assign:        {"issues.assigned", Amber, true},
	Unassign:      {"issues.unassigned", Gray, false},
	Comment:       {"issue_comment.created", Gray, false},
	EditComment:   {"issue_comment.edited", Gray, false},
	DeleteComment: {"issue_comment.deleted", Gray, false},
	Edit:          {"issues.edited", Gray, false},
	Milestone:     {"issues.milestoned", Amber, true},
	Demilestone:   {"issues.demilestoned", Gray, false},
	Type:          {"issues.typed", Blue, true},
	Untype:        {"issues.untyped", Gray, false},
	Lock:          {"issues.locked", Gray, true},
	Unlock:        {"issues.unlocked", Gray, false},
	Pin:           {"issues.pinned", Gray, false},
	Unpin:         {"issues.unpinned", Gray, false},
	Transfer:      {"issues.transferred", Purple, true},
	Delete:        {"issues.deleted", Red, true},
	Field:         {"issues.field_added", Amber, false},
	Unfield:       {"issues.field_removed", Gray, false},
	Relate:        {"", Gray, false},
	Project:       {"", Gray, false},
	Option:        {"", Gray, false},
	Branch:        {"", Gray, false},
	Read:          {"", Gray, false},
}

// SpecOf describes a kind.
func SpecOf(k Kind) Spec { return specs[k] }

// RunTypes are the activity types of workflow_run: the run of another
// workflow, which livw follows where a rule waits for one that a rule starts.
var RunTypes = []string{"requested", "in_progress", "completed"}

// pullRequest are the activity types of a pull request, raised alike for
// pull_request and pull_request_target.
var pullRequest = []string{
	"opened", "edited", "closed", "reopened", "synchronize", "converted_to_draft", "ready_for_review", "assigned", "unassigned", "labeled", "unlabeled", "locked", "unlocked", "review_requested", "review_request_removed", "auto_merge_enabled", "auto_merge_disabled", "milestoned", "demilestoned", "enqueued", "dequeued",
}

// Events are every event a workflow can start on, with its activity types, as
// listed in
// https://docs.github.com/actions/reference/workflows-and-actions/events-that-trigger-workflows
// An event with none has an empty list. repository_dispatch has types of its
// sender's naming: see Free.
var Events = map[string][]string{
	"branch_protection_rule": {"created", "edited", "deleted"},
	"check_run":              {"created", "rerequested", "completed", "requested_action"},
	"check_suite":            {"completed"},
	"create":                 nil,
	"delete":                 nil,
	"deployment":             nil,
	"deployment_status":      nil,
	"discussion": {
		"created", "edited", "deleted", "transferred", "pinned", "unpinned", "labeled", "unlabeled",
		"locked", "unlocked", "category_changed", "answered", "unanswered",
	},
	"discussion_comment": {"created", "edited", "deleted"},
	"fork":               nil,
	"gollum":             nil,
	"image_version":      nil,
	"issues": {
		"opened", "edited", "deleted", "transferred", "pinned", "unpinned", "closed", "reopened",
		"assigned", "unassigned", "labeled", "unlabeled", "locked", "unlocked", "milestoned",
		"demilestoned", "typed", "untyped", "field_added", "field_removed", "status_changed",
	},
	"issue_comment":               {"created", "edited", "deleted"},
	"label":                       {"created", "edited", "deleted"},
	"merge_group":                 {"checks_requested"},
	"milestone":                   {"created", "closed", "opened", "edited", "deleted"},
	"page_build":                  nil,
	"public":                      nil,
	"pull_request":                pullRequest,
	"pull_request_review":         {"submitted", "edited", "dismissed"},
	"pull_request_review_comment": {"created", "edited", "deleted"},
	"pull_request_target":         pullRequest,
	"push":                        nil,
	"registry_package":            {"published", "updated"},
	"release":                     {"published", "unpublished", "created", "edited", "deleted", "prereleased", "released"},
	"repository_dispatch":         nil,
	"schedule":                    nil,
	"status":                      nil,
	"watch":                       {"started"},
	"workflow_call":               nil,
	"workflow_dispatch":           nil,
	"workflow_run":                RunTypes,
}

// Free is the event whose types its sender names: a repository_dispatch's
// event_type. A name written under it is no mistake, and stands for itself.
const Free = "repository_dispatch"

// Defaults are the activity types an event starts a workflow on where the
// workflow names none, for the events that do not start on every one.
var Defaults = map[string][]string{
	"pull_request":        {"opened", "synchronize", "reopened"},
	"pull_request_target": {"opened", "synchronize", "reopened"},
}

// Typed says whether an event has activity types a workflow can name.
func Typed(event string) bool { return len(Events[event]) > 0 }

// TypesOf are the activity types a trigger starts on: those it names, or else
// the event's defaults, or "*" for every one. An event with no types has none.
func TypesOf(event string, named []string) []string {
	switch {
	case !Typed(event):
		return nil
	case len(named) > 0:
		return named
	case Defaults[event] != nil:
		return Defaults[event]
	}
	return []string{"*"}
}

// About are the events of an issue's life: an issue's own, and those of the
// pull request that carries its work. A workflow starting on one is about
// issues even where it changes none.
var About = map[string]bool{
	"issues": true, "issue_comment": true, "pull_request": true, "pull_request_target": true,
}

// people are the events a person raises, on GitHub or through an app, as
// opposed to those a machine does: a check, a deployment, a build.
var people = map[string]bool{
	"branch_protection_rule": true, "discussion": true, "discussion_comment": true, "fork": true,
	"gollum": true, "issues": true, "issue_comment": true, "label": true, "milestone": true,
	"public": true, "pull_request": true, "pull_request_review": true,
	"pull_request_review_comment": true, "pull_request_target": true, "release": true, "watch": true,
}

// ByPeople says whether a person raises the event, written with its type or
// not: "issues.opened" or "issues".
func ByPeople(event string) bool {
	name, _, _ := strings.Cut(event, ".")
	return people[name]
}

// ToneOf is the colour of an event: that of the operation raising it.
func ToneOf(event string) Tone {
	for _, s := range specs {
		if s.Event == event && s.Event != "" {
			return s.Tone
		}
	}
	return Gray
}
