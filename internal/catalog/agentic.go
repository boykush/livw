package catalog

// Agentic is the surface of a GitHub Agentic Workflow: the safe outputs its
// frontmatter declares, which gh-aw carries out for the agent.
const Agentic Surface = "gh-aw"

// safeOutput is what one safe output does to an issue. arg names the setting
// that lists what it may apply, and fields the settings with effects of their
// own; with arg unset, the agent picks the value when it runs.
type safeOutput struct {
	kind   Kind
	arg    string
	fields []field
	// fallback is the value gh-aw takes when arg is not set.
	fallback string
}

type field struct {
	setting string
	kind    Kind
}

// safeOutputs are those about issues, as listed in
// https://github.github.com/gh-aw/reference/safe-outputs/
var safeOutputs = map[string]safeOutput{
	"create-issue":       {kind: Open, fields: []field{{"labels", Label}, {"assignees", Assign}}},
	"update-issue":       {kind: Edit},
	"close-issue":        {kind: Close},
	"add-comment":        {kind: Comment},
	"add-labels":         {kind: Label, arg: "allowed"},
	"remove-labels":      {kind: Unlabel, arg: "allowed"},
	"assign-to-user":     {kind: Assign, arg: "allowed"},
	"unassign-from-user": {kind: Unassign, arg: "allowed"},
	"assign-to-agent":    {kind: Assign, arg: "name", fallback: "copilot"},
	"assign-milestone":   {kind: Milestone, arg: "allowed"},
	"set-issue-type":     {kind: Type, arg: "allowed"},
	"set-issue-field":    {kind: Field},
	"link-sub-issue":     {kind: Relate},
	"update-project":     {kind: Project, arg: "project"},
}

// SafeOutput reads one safe output from its settings, each as a list of
// values. ok is false for one that is no business of livw's.
func SafeOutput(name string, settings map[string][]string) (op Operation, ok bool) {
	s, ok := safeOutputs[name]
	if !ok {
		return Operation{}, false
	}
	op = Operation{Surface: Agentic, Name: name}
	values := settings[s.arg]
	if len(values) == 0 && s.fallback != "" {
		values = []string{s.fallback}
	}
	if s.arg == "" || len(values) == 0 {
		op.Effects = []Effect{{Kind: s.kind}}
	}
	for _, v := range values {
		op.Effects = append(op.Effects, effects(s.kind, v)...)
	}
	for _, f := range s.fields {
		for _, v := range settings[f.setting] {
			op.Effects = append(op.Effects, effects(f.kind, v)...)
		}
	}
	op.Effects = dedupe(op.Effects)
	return op, true
}
