package builder

import (
	"slices"
	"strings"

	"github.com/boykush/livw/internal/catalog"
	"github.com/boykush/livw/internal/declare"
	"github.com/boykush/livw/internal/graph"
	"github.com/boykush/livw/internal/i18n"
)

// machine is a Project's Status as a state machine: the declared options are
// its states, in their order, and the rules that set one are the transitions
// into it. Rows are those of the grid it is laid out in, its name taking the
// first.
type machine struct {
	Project, Field, Href string
	Rows                 int
	States               []mstate
}

// mstate is one Status. Undeclared is one a rule sets that the Project does
// not declare, which livw check reports.
type mstate struct {
	Name, Description, Tone string
	Row, Span               int
	Undeclared              bool
	In                      []transition
}

// transition is a rule that sets a Status, from where the lifecycle says an
// issue comes to it: the Statuses set further up the chain of rules, and,
// where the chain starts, a person or an outside app, or what else starts it.
type transition struct {
	Row           int
	From          []leaving
	Person        bool
	Origin        string
	Rule, Href    string
	Trigger       string
	Guard         *condition
	Purpose, Call string
}

// leaving is a Status a transition leaves.
type leaving struct {
	Name, Tone string
}

// tones are the site's colours for those GitHub offers an option.
var tones = map[string]string{
	"GRAY": "gray", "BLUE": "blue", "GREEN": "green", "YELLOW": "amber",
	"ORANGE": "orange", "RED": "red", "PINK": "pink", "PURPLE": "purple",
}

// machines draws the Status of every declared Project that has one.
func (r *renderer) machines() []machine {
	if r.decl == nil {
		return nil
	}
	var out []machine
	for _, p := range r.decl.Projects {
		f, ok := p.Status()
		if !ok {
			continue
		}
		m := machine{Project: p.Name, Field: f.Name, Href: r.source.file(p.File)}
		for _, o := range f.Options {
			tone := tones[o.Color]
			if tone == "" {
				tone = "gray"
			}
			m.States = append(m.States, mstate{Name: o.Name, Description: o.Description, Tone: tone})
		}
		if r.graph != nil {
			r.transitions(&m, p)
		}
		m.Rows = 1
		for i := range m.States {
			s := &m.States[i]
			s.Row, s.Span = m.Rows+1, max(1, len(s.In))
			for j := range s.In {
				s.In[j].Row = s.Row + j
			}
			m.Rows += s.Span
		}
		out = append(out, m)
	}
	return out
}

// set is one call of a rule that sets a Status, with the step's condition.
type set struct {
	status, guard, purpose, call string
}

// sets lists the Statuses a rule sets on a Project. One known only when the
// workflow runs leads nowhere livw can draw.
func sets(n *graph.Node, project declare.Project) []set {
	var out []set
	for _, s := range n.Job.Steps {
		for _, a := range s.Actions {
			status := a.Op.Arg(catalog.Option)
			if a.Op.Field != catalog.StatusField || status == "" || strings.Contains(status, "$") {
				continue
			}
			if p, ok := declare.ProjectOf([]declare.Project{project}, a.Op); !ok || p.Name != project.Name {
				continue
			}
			out = append(out, set{status, s.If, a.Purpose, a.Raw})
		}
	}
	return out
}

// transitions adds a transition for each Status a rule sets, from each place
// the lifecycle says an issue reaches the rule from.
func (r *renderer) transitions(m *machine, p declare.Project) {
	for _, n := range r.graph.InOrder() {
		calls := sets(n, p)
		if len(calls) == 0 {
			continue
		}
		from, person, origins := r.sources(n, p)
		for _, c := range calls {
			t := transition{
				Rule: n.Job.Name, Href: "rule/" + n.Key + ".html", Trigger: r.trigger(n),
				Guard: r.condition(and(n.Job.If, c.guard)), Purpose: c.purpose, Call: c.call,
			}
			i := m.state(c.status)
			for _, f := range m.order(from) {
				t.From = append(t.From, leaving{f, m.States[m.state(f)].Tone})
			}
			t.Person = person
			t.Origin = strings.Join(origins, i18n.T(r.cfg.Lang, "list.sep"))
			m.States[i].In = append(m.States[i].In, t)
		}
	}
}

// sources follows the lifecycle up from a rule to the Statuses the nearest
// rules before it set. A rule that sets none is passed through, to the rules
// before it in turn. Where nothing a rule does starts the next, the chain
// breaks: an issue event there is started by a person or an outside app, as
// the lifecycle marks it, and any other event (a schedule, a dispatch) is
// named as it is.
func (r *renderer) sources(n *graph.Node, project declare.Project) (from []string, person bool, origins []string) {
	seen := map[*graph.Node]bool{n: true}
	var walk func(m *graph.Node)
	walk = func(m *graph.Node) {
		ups := slices.Clone(m.After)
		if len(m.After) == 0 {
			for _, port := range m.In {
				var by []*graph.Node
				for _, l := range others(r.graph.Before(port), m) {
					if l.Starts != graph.StartsNo {
						by = append(by, l.Node)
					}
				}
				if len(by) > 0 {
					ups = append(ups, by...)
					continue
				}
				if _, issue := catalog.Events[strings.Split(port.Event, ".")[0]]; issue {
					person = true
				} else {
					origins = with(origins, i18n.Event(r.cfg.Lang, port.Event))
				}
			}
		}
		for _, up := range ups {
			if seen[up] {
				continue
			}
			seen[up] = true
			if calls := sets(up, project); len(calls) > 0 {
				for _, c := range calls {
					from = with(from, c.status)
				}
				continue
			}
			walk(up)
		}
	}
	walk(n)
	return from, person, origins
}

// order puts Statuses in the order the Project declares them.
func (m *machine) order(names []string) []string {
	out := slices.Clone(names)
	slices.SortStableFunc(out, func(a, b string) int { return m.state(a) - m.state(b) })
	return out
}

// state finds a Status by its name, and adds one the Project does not
// declare.
func (m *machine) state(name string) int {
	for i, s := range m.States {
		if s.Name == name {
			return i
		}
	}
	m.States = append(m.States, mstate{Name: name, Tone: "red", Undeclared: true})
	return len(m.States) - 1
}

// trigger is what starts a rule: its workflow's events, or the rules it
// waits for.
func (r *renderer) trigger(n *graph.Node) string {
	sep := i18n.T(r.cfg.Lang, "list.sep")
	if len(n.After) > 0 {
		var names []string
		for _, up := range n.After {
			names = append(names, up.Job.Name)
		}
		return i18n.T(r.cfg.Lang, "state.after", strings.Join(names, sep))
	}
	return strings.Join(r.triggers(n.Flow), sep)
}

// and is the condition of a step: the job's and its own.
func and(job, step string) string {
	switch {
	case job == "":
		return step
	case step == "":
		return job
	}
	return "(" + unwrap(job) + ") && (" + unwrap(step) + ")"
}

func unwrap(src string) string {
	src = strings.TrimSpace(src)
	if strings.HasPrefix(src, "${{") && strings.HasSuffix(src, "}}") && strings.Count(src, "${{") == 1 {
		return strings.TrimSpace(src[3 : len(src)-2])
	}
	return src
}

func with(list []string, v string) []string {
	if slices.Contains(list, v) {
		return list
	}
	return append(list, v)
}
