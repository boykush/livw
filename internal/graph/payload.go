package graph

import (
	"slices"
	"strings"

	"github.com/boykush/livw/internal/catalog"
)

// states are where an activity leaves an issue or a pull request.
var states = map[string]string{"opened": "open", "reopened": "open", "closed": "closed"}

// everywhere are the properties at the top of every event's payload.
var everywhere = []string{"action", "enterprise", "installation", "organization", "repository", "sender"}

// payloads are the other properties at the top of an event's payload, by its
// activity, as GitHub's webhook definitions give them
// (https://github.com/octokit/webhooks/tree/main/payload-schemas/api.github.com).
// An activity not here, such as an issue's typed, which they do not give yet,
// leaves every property unknown.
var payloads = map[string]map[string][]string{
	"issues": {
		"opened": {"issue", "changes"}, "edited": {"issue", "changes", "label"}, "deleted": {"issue"},
		"transferred": {"issue", "changes"}, "pinned": {"issue"}, "unpinned": {"issue"},
		"closed": {"issue"}, "reopened": {"issue"}, "assigned": {"issue", "assignee"},
		"unassigned": {"issue", "assignee"}, "labeled": {"issue", "label"}, "unlabeled": {"issue", "label"},
		"locked": {"issue"}, "unlocked": {"issue"}, "milestoned": {"issue", "milestone"},
		"demilestoned": {"issue", "milestone"},
	},
	"issue_comment": {
		"created": {"issue", "comment"}, "edited": {"issue", "comment", "changes"}, "deleted": {"issue", "comment"},
	},
	"pull_request": {
		"opened": {"number", "pull_request"}, "edited": {"number", "pull_request", "changes"},
		"closed": {"number", "pull_request"}, "reopened": {"number", "pull_request"},
		"synchronize":        {"number", "pull_request", "before", "after"},
		"converted_to_draft": {"number", "pull_request"}, "ready_for_review": {"number", "pull_request"},
		"assigned": {"number", "pull_request", "assignee"}, "unassigned": {"number", "pull_request", "assignee"},
		"labeled": {"number", "pull_request", "label"}, "unlabeled": {"number", "pull_request", "label"},
		"locked": {"number", "pull_request"}, "unlocked": {"number", "pull_request"},
		"review_requested":       {"number", "pull_request", "requested_reviewer", "requested_team"},
		"review_request_removed": {"number", "pull_request", "requested_reviewer", "requested_team"},
		"auto_merge_enabled":     {"number", "pull_request", "reason"},
		"auto_merge_disabled":    {"number", "pull_request", "reason"},
		"milestoned":             {"number", "pull_request", "milestone"},
		"demilestoned":           {"number", "pull_request", "milestone"},
		"enqueued":               {"number", "pull_request"}, "dequeued": {"number", "pull_request", "reason"},
	},
}

func init() {
	// pull_request_target carries the pull request as pull_request does.
	payloads["pull_request_target"] = payloads["pull_request"]
}

// carries says whether an event may carry the property at a path. Only a
// property of the event's payload, under github.event, is ever known to be
// missing; for an activity not named, every activity has to lack it.
func carries(event, action, path string) bool {
	rest, ok := strings.CutPrefix(path, "github.event.")
	if !ok {
		return true
	}
	top, _, _ := strings.Cut(rest, ".")
	if slices.Contains(everywhere, top) {
		return true
	}
	byAction, ok := payloads[event]
	if !ok {
		return true
	}
	if action != "" && action != "*" {
		props, ok := byAction[action]
		return !ok || slices.Contains(props, top)
	}
	for _, typ := range catalog.Events[event] {
		props, ok := byAction[typ]
		if !ok || slices.Contains(props, top) {
			return true
		}
	}
	return false
}
