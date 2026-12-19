package builder

import (
	"strings"

	"github.com/boykush/livw/internal/graph"
	"github.com/boykush/livw/internal/i18n"
)

// machine is a Project's Status as a state machine: the declared options are
// its states, and the rules that set one are the transitions into it. Rows
// are those of the grid it is laid out in, its name taking the first.
type machine struct {
	Project, Field, Href string
	Rows                 int
	States               []mstate
}

// mstate is one Status. Undeclared is one a workflow sets that the Project
// does not declare, which livw check reports.
type mstate struct {
	Name, Description, Tone string
	Row, Span               int
	Undeclared              bool
	In                      []transition
}

// transition is a rule that sets a Status, labelled as UML labels one: what
// starts it, and in brackets what it tests.
type transition struct {
	Row           int
	Rule, Href    string
	Trigger       string
	Guard         *condition
	Purpose, Call string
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
		for _, n := range r.graph.InOrder() {
			for _, s := range n.Job.Steps {
				for _, a := range s.Actions {
					status := ""
					if a.Project == p.Name {
						status = a.Op.Effects[0].Arg
					}
					// One known only when the workflow runs leads nowhere livw can draw.
					if status == "" || strings.Contains(status, "$") {
						continue
					}
					i := m.state(status)
					m.States[i].In = append(m.States[i].In, transition{
						Rule: n.Job.Name, Href: "rule/" + n.Key + ".html", Trigger: r.trigger(n),
						Guard: r.condition(and(n.Job.If, s.If)), Purpose: a.Purpose, Call: a.Raw,
					})
				}
			}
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

// state finds a Status by its name regardless of case, as the action does,
// and adds one the Project does not declare.
func (m *machine) state(name string) int {
	for i, s := range m.States {
		if strings.EqualFold(s.Name, name) {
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
