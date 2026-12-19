package builder

import (
	"slices"

	"github.com/boykush/livw/internal/graph"
	"github.com/boykush/livw/internal/i18n"
)

// facet narrows the list by one thing whose values are a closed set. What an
// `if:` compares with is any string at all, so it is not one.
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

// facets gives what to narrow by, and the values of each rule in it: the
// events it starts on, and the owners of its workflow.
func (r *renderer) facets() ([]facet, map[*graph.Node]map[string][]string) {
	lang := r.cfg.Lang
	trigger := facet{Name: "trigger", Text: i18n.T(lang, "filter.trigger")}
	owner := facet{Name: "owner", Text: i18n.T(lang, "filter.owner")}
	values := map[*graph.Node]map[string][]string{}
	for _, n := range r.graph.InOrder() {
		var events []string
		for _, p := range n.In {
			if !slices.Contains(events, p.Event) {
				events = append(events, p.Event)
				trigger.count(p.Event, i18n.Event(lang, p.Event))
			}
		}
		values[n] = map[string][]string{trigger.Name: events}
		if owners := r.owners.Owners(n.Flow.File); len(owners) > 0 {
			for _, o := range owners {
				owner.count(o, o)
			}
			values[n][owner.Name] = owners
		}
	}
	var out []facet
	for _, f := range []facet{trigger, owner} {
		if len(f.Options) > 0 {
			out = append(out, f)
		}
	}
	return out, values
}
