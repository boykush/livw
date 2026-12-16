package builder

import (
	"slices"
	"strings"

	"github.com/boykush/livw/internal/graph"
	"github.com/boykush/livw/internal/i18n"
)

// facet narrows the list by one thing the workflows make a condition of.
type facet struct {
	Name, Text string
	Options    []option
}

func (f *facet) count(value, text string) {
	for i := range f.Options {
		if f.Options[i].Value == value {
			f.Options[i].Count++
			return
		}
	}
	f.Options = append(f.Options, option{value, text, 1})
}

// properties name what an `if:` looks at, where two paths lead to the same
// thing or the path says less than a word would.
var properties = []struct {
	name  string
	paths []string
}{
	{"label", []string{"github.event.label.name", "github.event.issue.labels.*.name"}},
	{"type", []string{"github.event.type.name", "github.event.issue.type.name"}},
	{"milestone", []string{"github.event.milestone.title", "github.event.issue.milestone.title"}},
	{"assignee", []string{"github.event.assignee.login", "github.event.issue.assignee.login", "github.event.issue.assignees.*.login"}},
	{"author", []string{"github.event.issue.user.login"}},
	{"state", []string{"github.event.issue.state"}},
	{"reason", []string{"github.event.issue.state_reason"}},
	{"actor", []string{"github.actor", "github.triggering_actor"}},
}

// property is the facet a path belongs to. One livw has no word for keeps its
// path, and ok is false for what is not a property of the event.
func property(path string) (name string, ok bool) {
	for _, p := range properties {
		if slices.Contains(p.paths, path) {
			return p.name, true
		}
	}
	// The activity type is what the trigger already says.
	name, ok = strings.CutPrefix(path, "github.event.")
	return name, ok && name != "action"
}

// facets gives the conditions to narrow by, and the values of each workflow in
// them: what it starts on, and what its `if:` asks for.
func (r *renderer) facets() ([]facet, map[*graph.Node]map[string][]string) {
	lang := r.cfg.Lang
	all := []facet{{Name: "trigger", Text: i18n.T(lang, "filter.trigger")}}
	for _, p := range properties {
		all = append(all, facet{Name: p.name, Text: i18n.T(lang, "filter."+p.name)})
	}
	values := map[*graph.Node]map[string][]string{}
	add := func(n *graph.Node, name, value, text string) {
		if slices.Contains(values[n][name], value) {
			return
		}
		values[n][name] = append(values[n][name], value)
		i := slices.IndexFunc(all, func(f facet) bool { return f.Name == name })
		if i < 0 {
			i = len(all)
			all = append(all, facet{Name: name, Text: name})
		}
		all[i].count(value, text)
	}
	for _, n := range r.graph.InOrder() {
		values[n] = map[string][]string{}
		for _, p := range n.In {
			add(n, "trigger", p.Event, i18n.Event(lang, p.Event))
		}
		for _, c := range graph.Conds(n.Flow) {
			for _, t := range c.Tests() {
				if name, ok := property(t.Path); ok && t.Value != "" {
					add(n, name, t.Value, t.Value)
				}
			}
		}
	}
	return slices.DeleteFunc(all, func(f facet) bool { return len(f.Options) == 0 }), values
}
