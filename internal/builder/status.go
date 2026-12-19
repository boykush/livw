package builder

import (
	"slices"
	"strings"

	"github.com/boykush/livw/internal/config"
	"github.com/boykush/livw/internal/graph"
	"github.com/boykush/livw/internal/i18n"
)

// statusView is one declared list drawn as states, with the rules moving an
// issue between them.
type statusView struct {
	Name   string       `json:"name"`
	Text   string       `json:"text"`
	States []string     `json:"states"`
	Moves  []statusMove `json:"moves"`
	// Unknown are rules that add or take off a fact of the list, from an issue
	// whose facts there is no reading.
	Unknown []string `json:"unknown"`
}

// statusMove is a rule taking an issue from one state to another, by index.
type statusMove struct {
	From int    `json:"from"`
	To   int    `json:"to"`
	Rule string `json:"rule"`
	On   string `json:"on"`
}

// statuses derives a view for each declared list.
func (r *renderer) statuses() []statusView {
	var out []statusView
	for _, list := range r.cfg.Status.Lists() {
		v := deriveStatus(r.graph.InOrder(), r.cfg.Status.List(list), func(p graph.Port) string {
			return strings.TrimSpace(i18n.Event(r.cfg.Lang, p.Event) + " " + p.Arg)
		})
		v.Name, v.Text = list, i18n.T(r.cfg.Lang, "status."+list)
		out = append(out, v)
	}
	return out
}

func deriveStatus(nodes []*graph.Node, states []config.State, on func(graph.Port) string) statusView {
	v := statusView{States: []string{}, Moves: []statusMove{}, Unknown: []string{}}
	rank := map[string]int{}
	for i, s := range states {
		v.States = append(v.States, s.Name)
		for _, f := range s.Facts {
			rank[strings.ToLower(f)] = i
		}
	}
	declared := func(labels []string) []string {
		return slices.DeleteFunc(slices.Clone(labels), func(l string) bool {
			_, ok := rank[strings.ToLower(l)]
			return !ok
		})
	}
	// state is where an issue carrying the labels is, and -1 for nowhere.
	state := func(labels []string) int {
		at := -1
		for _, l := range declared(labels) {
			at = max(at, rank[strings.ToLower(l)])
		}
		if at < 0 && len(states[0].Facts) == 0 {
			return 0
		}
		return at
	}
	for _, n := range nodes {
		for _, m := range n.Moves {
			touches := len(declared(m.Add))+len(declared(m.Remove)) > 0
			if !touches {
				continue
			}
			from := -1
			if len(declared(m.Before)) > 0 {
				from = state(m.Before)
			}
			after := slices.DeleteFunc(append(slices.Clone(m.Before), m.Add...), func(l string) bool {
				return slices.ContainsFunc(m.Remove, func(r string) bool { return strings.EqualFold(r, l) })
			})
			to := state(after)
			if from < 0 || to < 0 {
				if !slices.Contains(v.Unknown, n.Key) {
					v.Unknown = append(v.Unknown, n.Key)
				}
				continue
			}
			move := statusMove{from, to, n.Key, on(m.Start)}
			if from != to && !slices.Contains(v.Moves, move) {
				v.Moves = append(v.Moves, move)
			}
		}
	}
	return v
}
