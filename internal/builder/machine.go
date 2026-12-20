package builder

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/boykush/livw/internal/catalog"
	"github.com/boykush/livw/internal/config"
	"github.com/boykush/livw/internal/declare"
	"github.com/boykush/livw/internal/graph"
	"github.com/boykush/livw/internal/i18n"
	"github.com/boykush/livw/internal/workflow"
)

// machine is a Project's Status as a state machine: the declared options are
// its states, in their order, and the rules that set one are the transitions
// into it. Rows are those of the grid it is laid out in, its name taking the
// first.
type machine struct {
	Project, Field, Href string
	Rows                 int
	States               []mstate
	// Flow is set where the Project declares which Status an item moves to
	// from which: the declared transitions, each with the rules that move it.
	Flow *flow
}

// flow is a Status whose transitions the Project declares. Index is the
// machine's place in the page's data, which the drawing script reads.
type flow struct {
	Index int
	Edges []edge
	// Apart are the declared Statuses no declared transition leads to or
	// from and no rule sets yet: a Project that brings its Status into livw
	// a part at a time leaves them for later.
	Apart []string
}

// edge is a declared transition: into To, from any of From, or from outside
// the Project where From is empty. Several From share one edge where the same
// rules move an item from each. Rules is empty where no rule moves it: a
// person does, on the Project.
type edge struct {
	ID    string
	From  []string
	To    string
	Rules []transition
}

// flowData is what the drawing script lays a flow out from.
type flowData struct {
	States []flowState `json:"states"`
	Edges  []flowEdge  `json:"edges"`
}

type flowState struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Tone        string `json:"tone"`
	Undeclared  bool   `json:"undeclared,omitempty"`
}

type flowEdge struct {
	ID    string     `json:"id"`
	From  []string   `json:"from"`
	To    string     `json:"to"`
	Rules []flowRule `json:"rules"`
}

type flowRule struct {
	Rule    string `json:"rule"`
	Trigger string `json:"trigger"`
}

// mstate is one Status. Undeclared is one a rule sets that the Project does
// not declare yet.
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
	out, _ := r.machinesAndFlows()
	return out
}

// machinesAndFlows also gives what the drawing script needs of each machine
// whose Project declares its transitions, in the order of their Index.
func (r *renderer) machinesAndFlows() ([]machine, []flowData) {
	if r.decl == nil {
		return nil, nil
	}
	var out []machine
	var data []flowData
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
		if f.Flows() {
			m.Flow = &flow{Index: len(data)}
			m.Flow.Edges, m.Flow.Apart = edges(f, m.States)
			for i := range m.Flow.Edges {
				m.Flow.Edges[i].ID = fmt.Sprintf("flow-%d-%d", m.Flow.Index, i)
			}
			data = append(data, m.Flow.data(m.States))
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
	return out, data
}

// edges lays the rules setting each Status over the transitions the field
// declares into it. A rule goes on those from the Statuses the lifecycle says
// an issue reaches it from; where it says none, or none of them is declared,
// on every transition into its Status. Transitions into one Status that the
// same rules move, and only rules, are one edge from each of their Statuses.
func edges(f declare.Field, states []mstate) (out []edge, apart []string) {
	in := map[string][]transition{}
	for _, s := range states {
		in[s.Name] = s.In
	}
	source := map[string]bool{}
	for _, o := range f.Options {
		for _, from := range o.From {
			source[from] = true
		}
	}
	options := slices.Clone(f.Options)
	for _, s := range states {
		if s.Undeclared && len(s.In) > 0 {
			options = append(options, declare.Option{Name: s.Name})
		}
	}
	order := map[string]int{}
	for i, o := range options {
		order[o.Name] = i
	}
	for _, o := range options {
		froms := o.From
		if len(froms) == 0 {
			if !source[o.Name] && len(in[o.Name]) == 0 {
				apart = append(apart, o.Name)
				continue
			}
			froms = []string{""}
		}
		start := len(out)
		for _, from := range froms {
			e := edge{To: o.Name}
			if from != "" {
				e.From = []string{from}
			}
			out = append(out, e)
		}
		for _, t := range in[o.Name] {
			var on []int
			for i := start; i < len(out); i++ {
				if len(out[i].From) > 0 && slices.ContainsFunc(t.From, func(l leaving) bool { return l.Name == out[i].From[0] }) {
					on = append(on, i)
				}
			}
			if len(on) == 0 {
				for i := start; i < len(out); i++ {
					on = append(on, i)
				}
			}
			for _, i := range on {
				out[i].Rules = append(out[i].Rules, t)
			}
		}
		out = append(out[:start], join(out[start:], order)...)
	}
	return out, apart
}

// join makes one edge of the transitions from earlier Statuses that the same
// rules move, keeping the first one's place. One back to an earlier Status
// keeps its own.
func join(es []edge, order map[string]int) []edge {
	var out []edge
	ahead := func(e edge) bool { return len(e.From) > 0 && order[e.From[0]] < order[e.To] }
	for _, e := range es {
		i := slices.IndexFunc(out, func(o edge) bool {
			return ahead(o) && ahead(e) && len(e.Rules) > 0 && sameRules(o.Rules, e.Rules)
		})
		if i < 0 {
			out = append(out, e)
			continue
		}
		out[i].From = append(out[i].From, e.From...)
	}
	return out
}

func sameRules(a, b []transition) bool {
	return slices.EqualFunc(a, b, func(x, y transition) bool { return x.Href == y.Href && x.Call == y.Call })
}

func (f *flow) data(states []mstate) flowData {
	d := flowData{States: []flowState{}, Edges: []flowEdge{}}
	for _, s := range states {
		if slices.Contains(f.Apart, s.Name) || s.Undeclared && len(s.In) == 0 {
			continue
		}
		d.States = append(d.States, flowState{s.Name, s.Description, s.Tone, s.Undeclared})
	}
	for _, e := range f.Edges {
		fe := flowEdge{ID: e.ID, From: e.From, To: e.To, Rules: []flowRule{}}
		if fe.From == nil {
			fe.From = []string{}
		}
		for _, t := range e.Rules {
			fe.Rules = append(fe.Rules, flowRule{t.Rule, t.Trigger})
		}
		d.Edges = append(d.Edges, fe)
	}
	return d
}

// Strays are the rules that set a Status from one the lifecycle says an issue
// comes from, where the field declares no transition from there: each with
// the Status it comes from and the one it sets.
func (m machine) strays(f declare.Field) []stray {
	if !f.Flows() {
		return nil
	}
	var out []stray
	for _, s := range m.States {
		// A Status without from has no transitions declared into it yet: that
		// is a part left for later, not a rule against the declaration.
		o, ok := f.Option(s.Name)
		if !ok || len(o.From) == 0 {
			continue
		}
		for _, t := range s.In {
			for _, l := range t.From {
				if !slices.Contains(o.From, l.Name) {
					out = append(out, stray{From: l.Name, To: s.Name, Rule: t.Rule, Call: t.Call})
				}
			}
		}
	}
	return out
}

// stray is one rule that moves an item along a transition the field does not
// declare.
type stray struct {
	From, To, Rule, Call string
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
	m.States = append(m.States, mstate{Name: name, Tone: "gray", Undeclared: true})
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

// Strays reports, for livw check, every rule that moves an item along a
// transition its Project does not declare: one the lifecycle says it comes
// from, where the Status it sets names other options in from. A Status
// without from is not yet declared, so no rule setting it is reported.
func Strays(root string, flows []*workflow.Workflow, d *declare.Declarations) ([]workflow.Problem, error) {
	if d == nil {
		return nil, nil
	}
	cfg, err := config.Load(filepath.Join(root, config.File))
	if err != nil {
		return nil, err
	}
	r := &renderer{cfg: cfg, graph: graph.Build(flows, cfg.Kinds), decl: d}
	var out []workflow.Problem
	ms, _ := r.machinesAndFlows()
	for _, m := range ms {
		p, _ := declare.FindProject(d.Projects, m.Project)
		f, _ := p.Status()
		for _, s := range m.strays(f) {
			o, _ := f.Option(s.To)
			out = append(out, workflow.Problem{File: p.File, Line: o.Line, Message: fmt.Sprintf(
				"rule %q sets %s %q on an issue that comes from %q, which option %q does not name in from", s.Rule, f.Name, s.To, s.From, s.To)})
		}
	}
	return out, nil
}
