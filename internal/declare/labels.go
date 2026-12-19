package declare

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/boykush/livw/internal/workflow"
	"gopkg.in/yaml.v3"
)

// DefaultColor is the colour of a label that declares none: GitHub's own gray.
const DefaultColor = "ededed"

// Label is one label as GitHub keeps it. Color is six hex digits, lower case,
// with no #.
type Label struct {
	Name        string `json:"name"`
	Color       string `json:"color"`
	Description string `json:"description"`
	// Line is where the declaration names it; zero for a label on GitHub.
	Line int `json:"-"`
}

var color = regexp.MustCompile(`^#?[0-9a-fA-F]{6}$`)

// ParseLabels reads a labels file: a list of labels, each with a name and
// optionally a color and a description. A label that declares no color or
// description has the default one, and apply sets it so.
func ParseLabels(file string, data []byte) ([]Label, []workflow.Problem) {
	var problems []workflow.Problem
	report := func(line int, format string, args ...any) {
		problems = append(problems, workflow.Problem{File: file, Line: line, Message: fmt.Sprintf(format, args...)})
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		report(1, "%v", err)
		return nil, problems
	}
	if len(doc.Content) == 0 {
		return nil, nil
	}
	list := doc.Content[0]
	if list.Kind != yaml.SequenceNode {
		report(list.Line, "not a list of labels")
		return nil, problems
	}
	var out []Label
	for _, n := range list.Content {
		if n.Kind != yaml.MappingNode {
			report(n.Line, "a label is a mapping with name, color and description")
			continue
		}
		l, before := Label{Color: DefaultColor, Line: n.Line}, len(problems)
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if v.Kind != yaml.ScalarNode {
				report(v.Line, "%s is not text", k.Value)
				continue
			}
			switch k.Value {
			case "name":
				l.Name = strings.TrimSpace(v.Value)
			case "description":
				l.Description = v.Value
			case "color":
				if !color.MatchString(v.Value) {
					// An unquoted #rrggbb is a YAML comment, which leaves the value empty.
					report(v.Line, "color %q is not six hex digits such as \"d73a4a\"", v.Value)
					continue
				}
				l.Color = strings.ToLower(strings.TrimPrefix(v.Value, "#"))
			default:
				report(k.Line, "unknown key %q: a label has name, color and description", k.Value)
			}
		}
		if l.Name == "" {
			if k := keyOf(n, "name"); k == nil || len(problems) == before {
				report(n.Line, "a label needs a name")
			}
			continue
		}
		// GitHub tells labels apart regardless of case.
		if i := slices.IndexFunc(out, func(m Label) bool { return strings.EqualFold(m.Name, l.Name) }); i >= 0 {
			report(n.Line, "label %q is declared again, first at line %d", l.Name, out[i].Line)
			continue
		}
		// A broken entry still declares its name; apply refuses while it is broken.
		out = append(out, l)
	}
	return out, problems
}

// Find looks a label up by name, as GitHub does: regardless of case.
func Find(labels []Label, name string) (Label, bool) {
	i := slices.IndexFunc(labels, func(l Label) bool { return strings.EqualFold(l.Name, name) })
	if i < 0 {
		return Label{}, false
	}
	return labels[i], true
}

// Update is a label on GitHub that differs from its declaration.
type Update struct {
	// Name is the label's name on GitHub, which may differ in case.
	Name string
	Old  Label
	New  Label
}

// Plan is what apply changes. It never deletes: Undeclared are the labels on
// GitHub that no declaration names, left as they are.
type Plan struct {
	Create     []Label
	Update     []Update
	Undeclared []string
}

// Empty says there is nothing to create or update.
func (p Plan) Empty() bool { return len(p.Create) == 0 && len(p.Update) == 0 }

// Diff compares the declared labels with those on GitHub.
func Diff(declared, existing []Label) Plan {
	var p Plan
	for _, d := range declared {
		e, ok := Find(existing, d.Name)
		switch {
		case !ok:
			p.Create = append(p.Create, d)
		case e.Name != d.Name || !strings.EqualFold(e.Color, d.Color) || e.Description != d.Description:
			p.Update = append(p.Update, Update{Name: e.Name, Old: e, New: d})
		}
	}
	for _, e := range existing {
		if _, ok := Find(declared, e.Name); !ok {
			p.Undeclared = append(p.Undeclared, e.Name)
		}
	}
	return p
}

// Changes describes an update, field by field.
func (u Update) Changes() []string {
	var out []string
	if u.Old.Name != u.New.Name {
		out = append(out, fmt.Sprintf("name %q → %q", u.Old.Name, u.New.Name))
	}
	if !strings.EqualFold(u.Old.Color, u.New.Color) {
		out = append(out, fmt.Sprintf("color %s → %s", u.Old.Color, u.New.Color))
	}
	if u.Old.Description != u.New.Description {
		out = append(out, fmt.Sprintf("description %q → %q", u.Old.Description, u.New.Description))
	}
	return out
}

func keyOf(n *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i]
		}
	}
	return nil
}
