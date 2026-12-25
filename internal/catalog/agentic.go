package catalog

import (
	"regexp"
	"strings"
)

// Agentic is the surface of a GitHub Agentic Workflow: the safe outputs its
// frontmatter declares, which gh-aw carries out for the agent.
const Agentic Surface = "gh-aw"

// safeOutput is what one safe output does. args are the settings that list what
// it may apply; where none is set, the agent picks the value when it runs.
type safeOutput struct {
	kind Kind
	args []string
	// also are the settings with effects of their own.
	also []setting
	// fallback is the value gh-aw takes when args are not set.
	fallback string
}

// setting is one key of a safe output and what it adds. A bare one has its
// effect by being there, whatever its value.
type setting struct {
	name string
	kind Kind
	bare bool
}

// safeOutputs are those about issues and pull requests, as gh-aw v1.5.4 lists
// them in https://github.github.com/gh-aw/reference/safe-outputs/
var safeOutputs = map[string]safeOutput{
	"create-issue": {kind: Open, also: []setting{{name: "labels", kind: Label}, {name: "assignees", kind: Assign}}},
	// A status may be set to open or to closed.
	"update-issue":       {kind: Edit, also: []setting{{"status", Close, true}, {"status", Reopen, true}}},
	"close-issue":        {kind: Close},
	"add-comment":        {kind: Comment},
	"add-labels":         {kind: Label, args: []string{"allowed"}},
	"remove-labels":      {kind: Unlabel, args: []string{"allowed"}},
	"assign-to-user":     {kind: Assign, args: []string{"allowed"}},
	"unassign-from-user": {kind: Unassign, args: []string{"allowed"}},
	"assign-to-agent":    {kind: Assign, args: []string{"name"}, fallback: "copilot"},
	"assign-milestone":   {kind: Milestone, args: []string{"allowed"}},
	"set-issue-type":     {kind: Type, args: []string{"allowed"}},
	"set-issue-field":    {kind: Field},
	"link-sub-issue":     {kind: Relate},
	"update-project":     {kind: Project, args: []string{"project"}},

	"create-pull-request": {kind: PROpen, also: []setting{
		{name: "labels", kind: PRLabel}, {name: "assignees", kind: PRAssign},
		{name: "reviewers", kind: PRRequest}, {name: "team-reviewers", kind: PRRequest},
	}},
	"update-pull-request":                {kind: PREdit},
	"close-pull-request":                 {kind: PRClose},
	"merge-pull-request":                 {kind: PRMerge},
	"add-reviewer":                       {kind: PRRequest, args: []string{"allowed-reviewers", "allowed-team-reviewers"}},
	"push-to-pull-request-branch":        {kind: PRSync},
	"create-pull-request-review-comment": {kind: PRReviewComment},
}

// onPR are the kinds of the safe outputs that work on an issue and a pull
// request alike, with what they are on a pull request.
var onPR = map[Kind]Kind{
	Comment: PRComment, Label: PRLabel, Unlabel: PRUnlabel, Assign: PRAssign, Unassign: PRUnassign,
}

var projectURL = regexp.MustCompile(`^https://github\.com/(?:orgs|users)/([^/]+)/projects/(\d+)`)

// SafeOutput reads one safe output from its settings, each as a list of
// values. pr says that it acts on a pull request where it could act on either.
// ok is false for one that is no business of livw's.
func SafeOutput(name string, settings map[string][]string, pr bool) (op Operation, ok bool) {
	s, ok := safeOutputs[name]
	if !ok {
		return Operation{}, false
	}
	kind := s.kind
	if k, either := onPR[kind]; either && pr {
		kind = k
	}
	op = Operation{Surface: Agentic, Name: name}
	var values []string
	for _, a := range s.args {
		values = append(values, settings[a]...)
	}
	if len(values) == 0 && s.fallback != "" {
		values = []string{s.fallback}
	}
	if m := projectURL.FindStringSubmatch(strings.Join(values, "")); kind == Project && m != nil {
		op.Owner, values = m[1], []string{m[2]}
	}
	if len(values) == 0 {
		op.Effects = []Effect{{Kind: kind}}
	}
	add := func(k Kind, v string) {
		op.Effects = append(op.Effects, Effect{Kind: k, Arg: v, Pattern: strings.Contains(v, "*")})
	}
	for _, v := range values {
		add(kind, v)
	}
	for _, f := range s.also {
		given, set := settings[f.name]
		if f.bare && set {
			add(f.kind, "")
			continue
		}
		for _, v := range given {
			add(f.kind, v)
		}
	}
	op.Effects = dedupe(op.Effects)
	return op, true
}
