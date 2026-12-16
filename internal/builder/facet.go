package builder

import (
	"slices"
	"strings"

	"github.com/boykush/livw/internal/catalog"
	"github.com/boykush/livw/internal/i18n"
)

// facet narrows the list by one property of a workflow.
type facet struct {
	Name, Text string
	Options    []option
	values     func(card) []string
	words      func(value string) string
}

func (f *facet) count(value string) {
	for i := range f.Options {
		if f.Options[i].Value == value {
			f.Options[i].Count++
			return
		}
	}
	f.Options = append(f.Options, option{value, f.words(value), 1})
}

// properties are those of an issue that a workflow names a value for. Another
// property is one more line here, as long as the catalog keeps its value.
var properties = []struct {
	name  string
	kinds []catalog.Kind
}{
	{"label", []catalog.Kind{catalog.Label, catalog.Unlabel}},
	{"type", []catalog.Kind{catalog.Type, catalog.Untype}},
	{"milestone", []catalog.Kind{catalog.Milestone}},
	{"assignee", []catalog.Kind{catalog.Assign, catalog.Unassign}},
	{"project", []catalog.Kind{catalog.Project}},
}

func (r *renderer) facets() []facet {
	lang := r.cfg.Lang
	out := []facet{
		{Name: "trigger", Text: i18n.T(lang, "filter.start"),
			words: func(v string) string { return i18n.Event(lang, v) },
			values: func(c card) (vs []string) {
				for _, p := range c.In {
					vs = append(vs, p.Event)
				}
				return vs
			}},
		{Name: "action", Text: i18n.T(lang, "job.action"),
			words: func(v string) string { return i18n.T(lang, "kind."+v) },
			values: func(c card) (vs []string) {
				for _, d := range c.Does {
					vs = append(vs, string(d.Kind))
				}
				return vs
			}},
	}
	for _, p := range properties {
		out = append(out, facet{Name: p.name, Text: i18n.T(lang, "filter."+p.name),
			words: func(v string) string { return v },
			values: func(c card) (vs []string) {
				for _, port := range slices.Concat(c.In, c.From) {
					if slices.ContainsFunc(p.kinds, func(k catalog.Kind) bool { return catalog.SpecOf(k).Event == port.Event }) {
						vs = append(vs, port.Arg)
					}
				}
				for _, d := range c.Does {
					if slices.Contains(p.kinds, d.Kind) {
						vs = append(vs, d.Arg)
					}
				}
				for _, k := range c.Kinds {
					if v, ok := strings.CutPrefix(k, p.name+":"); ok {
						vs = append(vs, v)
					}
				}
				return vs
			}})
	}
	return out
}
