// Package catalog is the closed set of GitHub operations and events livw knows.
// A site is drawn from these types alone, so an operation that is not here is an
// error in the workflow's annotation, never a box with free text in it.
package catalog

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

// Events are the activity types of the events livw follows, as listed in
// https://docs.github.com/actions/reference/workflows-and-actions/events-that-trigger-workflows
// A pull request is followed as what carries an issue's work.
var Events = map[string][]string{
	"issues": {
		"opened", "edited", "deleted", "transferred", "pinned", "unpinned", "closed", "reopened",
		"assigned", "unassigned", "labeled", "unlabeled", "locked", "unlocked", "milestoned",
		"demilestoned", "typed", "untyped", "field_added", "field_removed", "status_changed",
	},
	"issue_comment": {"created", "edited", "deleted"},
	"pull_request": {
		"opened", "edited", "closed", "reopened", "synchronize", "converted_to_draft", "ready_for_review", "assigned", "unassigned", "labeled", "unlabeled", "locked", "unlocked", "review_requested", "review_request_removed", "auto_merge_enabled", "auto_merge_disabled", "milestoned", "demilestoned", "enqueued", "dequeued",
	},
}

// RunTypes are the activity types of workflow_run: the run of another
// workflow, which livw follows where a rule waits for one that a rule starts.
var RunTypes = []string{"requested", "in_progress", "completed"}

// ToneOf is the colour of an event: that of the operation raising it.
func ToneOf(event string) Tone {
	for _, s := range specs {
		if s.Event == event && s.Event != "" {
			return s.Tone
		}
	}
	return Gray
}
