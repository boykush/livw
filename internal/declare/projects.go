package declare

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/boykush/livw/internal/catalog"
	"github.com/boykush/livw/internal/github"
	"github.com/boykush/livw/internal/workflow"
	"gopkg.in/yaml.v3"
)

// ProjectsDir holds a folder for each Project, with its declaration in
// ProjectFile. Every other file in the folder is left to people.
var ProjectsDir = filepath.Join(Dir, "projects")

// ProjectFile is the name of a Project's declaration in its folder.
const ProjectFile = "project.yaml"

// Colors are the colours GitHub offers a single-select option, as the API
// names them.
var Colors = []string{"GRAY", "BLUE", "GREEN", "YELLOW", "ORANGE", "RED", "PINK", "PURPLE"}

// Project is the declaration of one Project (v2).
type Project struct {
	// File is the declaration's path from the repository's root.
	File string
	// Name is the Project's folder, by which a workflow names it. Load sets
	// it, as the file alone does not say where it is.
	Name   string
	Owner  string
	Number int
	Fields []Field
}

// Field is a single-select field of a Project, such as Status.
type Field struct {
	Name    string
	Options []Option
	// Remove names the options on GitHub to delete, which takes the value off
	// every item that has it. An option neither declared nor named here stays.
	Remove []string
	Line   int
}

// Option is one value of a field. An empty Color or Description keeps the one
// on GitHub, or for a new option is gray and empty. From names the options an
// item may move to this one from, which livw draws and checks but never sends
// to GitHub: a field where any option has it declares its transitions, and
// there an option without it is where items enter.
type Option struct {
	Name        string
	Color       string
	Description string
	From        []string
	Line        int
}

// Flows says the field declares its transitions: some option names where it
// is moved from.
func (f Field) Flows() bool {
	return slices.ContainsFunc(f.Options, func(o Option) bool { return len(o.From) > 0 })
}

// StatusField is GitHub's own name for the field that says where an item
// stands, which the lifecycle draws as a state machine.
const StatusField = catalog.StatusField

// Status is the Project's Status field, if it declares one.
func (p Project) Status() (Field, bool) { return p.Field(StatusField) }

// Field finds a declared field by its name.
func (p Project) Field(name string) (Field, bool) {
	i := slices.IndexFunc(p.Fields, func(f Field) bool { return f.Name == name })
	if i < 0 {
		return Field{}, false
	}
	return p.Fields[i], true
}

// Option finds an option by its name.
func (f Field) Option(name string) (Option, bool) {
	i := slices.IndexFunc(f.Options, func(o Option) bool { return o.Name == name })
	if i < 0 {
		return Option{}, false
	}
	return f.Options[i], true
}

// FindProject finds a declared Project by its folder.
func FindProject(projects []Project, name string) (Project, bool) {
	i := slices.IndexFunc(projects, func(p Project) bool { return p.Name == name })
	if i < 0 {
		return Project{}, false
	}
	return projects[i], true
}

// ProjectOf finds the declared Project an operation names: by its folder, as
// an annotation does, or by its owner and number, as gh project does.
func ProjectOf(projects []Project, op catalog.Operation) (Project, bool) {
	name := op.Arg(catalog.Project)
	if p, ok := FindProject(projects, name); ok {
		return p, true
	}
	i := slices.IndexFunc(projects, func(p Project) bool {
		return op.Owner != "" && strings.EqualFold(p.Owner, op.Owner) && strconv.Itoa(p.Number) == name
	})
	if i < 0 {
		return Project{}, false
	}
	return projects[i], true
}

// ParseProject reads the declaration of a Project.
func ParseProject(file string, data []byte) (Project, []workflow.Problem) {
	p := Project{File: file}
	var problems []workflow.Problem
	report := func(line int, format string, args ...any) {
		problems = append(problems, workflow.Problem{File: file, Line: line, Message: fmt.Sprintf(format, args...)})
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		report(1, "%v", err)
		return p, problems
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		report(1, "a Project is a mapping with owner, number and fields")
		return p, problems
	}
	top := doc.Content[0]
	for i := 0; i+1 < len(top.Content); i += 2 {
		k, v := top.Content[i], top.Content[i+1]
		switch k.Value {
		case "owner":
			if v.Kind == yaml.ScalarNode {
				p.Owner = strings.TrimSpace(v.Value)
			}
		case "number":
			if err := v.Decode(&p.Number); err != nil || v.Kind != yaml.ScalarNode || p.Number <= 0 {
				report(v.Line, "number %q is not a Project's number, as in its URL", v.Value)
				p.Number = -1
			}
		case "fields":
			if v.Kind != yaml.MappingNode {
				report(v.Line, "fields is a mapping from a field's name to its options")
				continue
			}
			for j := 0; j+1 < len(v.Content); j += 2 {
				p.Fields = append(p.Fields, parseField(v.Content[j], v.Content[j+1], report))
			}
		default:
			report(k.Line, "unknown key %q: a Project has owner, number and fields", k.Value)
		}
	}
	if p.Owner == "" {
		report(top.Line, "a Project needs an owner, the user or organization it belongs to")
	}
	if p.Number == 0 {
		report(top.Line, "a Project needs a number, as in its URL")
	}
	return p, problems
}

func parseField(k, v *yaml.Node, report func(int, string, ...any)) Field {
	f := Field{Name: k.Value, Line: k.Line}
	entries := 0
	if v.Kind != yaml.MappingNode {
		report(v.Line, "field %s is a mapping with options", f.Name)
		return f
	}
	for i := 0; i+1 < len(v.Content); i += 2 {
		key, val := v.Content[i], v.Content[i+1]
		switch key.Value {
		case "options":
			if val.Kind != yaml.SequenceNode {
				report(val.Line, "options is a list")
				continue
			}
			entries += len(val.Content)
			for _, n := range val.Content {
				if o, ok := parseOption(n, report); ok {
					if j := slices.IndexFunc(f.Options, func(m Option) bool { return strings.EqualFold(m.Name, o.Name) }); j >= 0 {
						report(n.Line, "option %q is declared again, first at line %d", o.Name, f.Options[j].Line)
						continue
					}
					f.Options = append(f.Options, o)
				}
			}
		case "remove":
			if val.Kind != yaml.SequenceNode {
				report(val.Line, "remove is a list of option names")
				continue
			}
			for _, n := range val.Content {
				if n.Kind != yaml.ScalarNode || strings.TrimSpace(n.Value) == "" {
					report(n.Line, "remove lists option names")
					continue
				}
				f.Remove = append(f.Remove, strings.TrimSpace(n.Value))
			}
		default:
			report(key.Line, "unknown key %q: a field has options and remove", key.Value)
		}
	}
	// A broken option is reported on its own.
	if entries == 0 {
		report(f.Line, "field %s declares no options", f.Name)
	}
	for _, r := range f.Remove {
		if j := slices.IndexFunc(f.Options, func(o Option) bool { return strings.EqualFold(o.Name, r) }); j >= 0 {
			report(f.Options[j].Line, "option %q is both declared and removed", f.Options[j].Name)
		}
	}
	for i, o := range f.Options {
		var from []string
		for _, name := range o.From {
			j := slices.IndexFunc(f.Options, func(m Option) bool { return strings.EqualFold(m.Name, name) })
			switch {
			case j < 0:
				report(o.Line, "option %q is moved to from %q, which field %s does not declare", o.Name, name, f.Name)
			case j == i:
				report(o.Line, "option %q is moved to from itself", o.Name)
			case slices.Contains(from, f.Options[j].Name):
				report(o.Line, "option %q names %q in from twice", o.Name, name)
			default:
				from = append(from, f.Options[j].Name)
			}
		}
		f.Options[i].From = from
	}
	return f
}

func parseOption(n *yaml.Node, report func(int, string, ...any)) (Option, bool) {
	if n.Kind != yaml.MappingNode {
		report(n.Line, "an option is a mapping with name, color, description and from")
		return Option{}, false
	}
	o := Option{Line: n.Line}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if k.Value == "from" {
			if v.Kind != yaml.SequenceNode {
				report(v.Line, "from is a list of the options an item is moved from")
				continue
			}
			for _, m := range v.Content {
				if m.Kind != yaml.ScalarNode || strings.TrimSpace(m.Value) == "" {
					report(m.Line, "from lists option names")
					continue
				}
				o.From = append(o.From, strings.TrimSpace(m.Value))
			}
			continue
		}
		if v.Kind != yaml.ScalarNode {
			report(v.Line, "%s is not text", k.Value)
			continue
		}
		switch k.Value {
		case "name":
			o.Name = strings.TrimSpace(v.Value)
		case "description":
			o.Description = v.Value
		case "color":
			c := strings.ToUpper(strings.TrimSpace(v.Value))
			if !slices.Contains(Colors, c) {
				report(v.Line, "color %q is not one of %s", v.Value, strings.ToLower(strings.Join(Colors, ", ")))
				continue
			}
			o.Color = c
		default:
			report(k.Line, "unknown key %q: an option has name, color, description and from", k.Value)
		}
	}
	if o.Name == "" {
		report(n.Line, "an option needs a name")
		return o, false
	}
	return o, true
}

// OptionPlan is what apply makes of a field's options. Want is every option
// as the field will have it, in order: the declared ones, then those on GitHub
// that are neither declared nor removed. Each keeps the ID it has on GitHub,
// so that the items set to it keep their value.
type OptionPlan struct {
	Want       []github.Option
	Create     []string
	Update     []string
	Remove     []string
	Undeclared []string
	// Order is the order before and after, when it changes.
	Order [2][]string
}

// Empty says the field already has the options it would be given.
func (p OptionPlan) Empty() bool {
	return len(p.Create) == 0 && len(p.Update) == 0 && len(p.Remove) == 0 && p.Order[0] == nil
}

// PlanOptions compares a field's declared options with those on GitHub. An
// option is the same one when its name is, regardless of case.
func PlanOptions(f Field, existing []github.Option) OptionPlan {
	var p OptionPlan
	find := func(name string) int {
		return slices.IndexFunc(existing, func(o github.Option) bool { return strings.EqualFold(o.Name, name) })
	}
	for _, d := range f.Options {
		i := find(d.Name)
		if i < 0 {
			p.Create = append(p.Create, fmt.Sprintf("%s (color %s, description %q)", d.Name, cmp.Or(d.Color, "GRAY"), d.Description))
			p.Want = append(p.Want, github.Option{Name: d.Name, Color: cmp.Or(d.Color, "GRAY"), Description: d.Description})
			continue
		}
		e := existing[i]
		w := github.Option{ID: e.ID, Name: d.Name, Color: cmp.Or(d.Color, e.Color), Description: e.Description}
		if d.Description != "" {
			w.Description = d.Description
		}
		var changes []string
		if w.Name != e.Name {
			changes = append(changes, fmt.Sprintf("name %q → %q", e.Name, w.Name))
		}
		if w.Color != e.Color {
			changes = append(changes, fmt.Sprintf("color %s → %s", e.Color, w.Color))
		}
		if w.Description != e.Description {
			changes = append(changes, fmt.Sprintf("description %q → %q", e.Description, w.Description))
		}
		if len(changes) > 0 {
			p.Update = append(p.Update, e.Name+": "+strings.Join(changes, ", "))
		}
		p.Want = append(p.Want, w)
	}
	var before, after []string
	for _, e := range existing {
		removed := slices.ContainsFunc(f.Remove, func(r string) bool { return strings.EqualFold(r, e.Name) })
		declared := slices.ContainsFunc(f.Options, func(d Option) bool { return strings.EqualFold(d.Name, e.Name) })
		switch {
		case removed:
			p.Remove = append(p.Remove, e.Name)
			continue
		case !declared:
			p.Undeclared = append(p.Undeclared, e.Name)
			p.Want = append(p.Want, e)
		}
		before = append(before, e.Name)
	}
	for _, w := range p.Want {
		if w.ID != "" {
			after = append(after, w.Name)
		}
	}
	if !slices.EqualFunc(before, after, strings.EqualFold) {
		p.Order = [2][]string{before, after}
	}
	return p
}
