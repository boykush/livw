package builder

import (
	"encoding/json"
	"html/template"
	"slices"
	"strings"

	"github.com/boykush/livw/internal/catalog"
	"github.com/boykush/livw/internal/cron"
	"github.com/boykush/livw/internal/graph"
	"github.com/boykush/livw/internal/i18n"
	"github.com/boykush/livw/internal/workflow"
)

// box is one shape in a picture: a state an issue is in, the rule the page is
// about, or a rule next to it.
type box struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Title string `json:"title"`
	Small string `json:"small,omitempty"`
	// Hint is what Small was read from, where that says more.
	Hint   string       `json:"hint,omitempty"`
	Tone   catalog.Tone `json:"tone,omitempty"`
	Code   string       `json:"code,omitempty"`
	Href   string       `json:"href,omitempty"`
	Does   []doing      `json:"does,omitempty"`
	People bool         `json:"people,omitempty"`
	// Agent says an agent carries out the rule next to this one. The page's
	// own rule says so in its heading.
	Agent bool `json:"agent,omitempty"`
	// Test is what the rule tests, and Acts its calls, written out where the
	// picture is the whole page.
	Test *condition `json:"test,omitempty"`
	Acts []act      `json:"acts,omitempty"`
}

type line struct {
	From string `json:"from"`
	To   string `json:"to"`
	How  string `json:"how"`
}

type picture struct {
	Boxes []*box `json:"boxes"`
	Lines []line `json:"lines"`
}

func (p *picture) box(b box) *box {
	for _, have := range p.Boxes {
		if have.ID == b.ID {
			return have
		}
	}
	p.Boxes = append(p.Boxes, &b)
	return &b
}

func (p *picture) line(from, to *box, how string) {
	for i, l := range p.Lines {
		if l.From == from.ID && l.To == to.ID {
			if how == "yes" {
				p.Lines[i].How = how
			}
			return
		}
	}
	p.Lines = append(p.Lines, line{From: from.ID, To: to.ID, How: how})
}

// picture draws one rule from what starts it to what it leaves behind, with the
// rules one step away at either side.
func (r *renderer) picture(n *graph.Node) picture {
	p := picture{}
	b := box{ID: "job " + n.Job.ID, Type: "job", Title: n.Job.Name}
	for _, s := range n.Job.Steps {
		for _, a := range s.Actions {
			for _, d := range r.does(a) {
				if !slices.Contains(b.Does, d) {
					b.Does = append(b.Does, d)
				}
			}
		}
	}
	job := p.box(b)
	for _, up := range n.After {
		p.line(p.box(neighbour("before ", up)), job, "yes")
	}
	if len(n.After) == 0 {
		for _, in := range n.In {
			p.line(r.before(&p, n, in, n), job, "yes")
		}
	}
	for _, from := range n.From {
		p.line(r.before(&p, n, from, nil), job, "from")
	}
	for _, e := range n.Out {
		next, waiting := others(r.graph.Next(e), n), others(r.graph.Waiting(e), n)
		if !e.State && len(next) == 0 {
			continue
		}
		s := p.box(r.state(e.Port))
		p.line(job, s, "yes")
		for _, l := range next {
			p.line(s, p.box(neighbour("next ", l.Node)), string(l.Starts))
		}
		for _, l := range waiting {
			p.line(s, p.box(neighbour("next ", l.Node)), "from")
		}
	}
	for _, m := range r.graph.Then(n) {
		p.line(job, p.box(neighbour("next ", m)), "yes")
	}
	return p
}

// before draws a state the rule works on, and who puts an issue there. to is
// the rule where it starts there, whose conditions who puts it there has to
// meet, and nil where the rule waits for an issue in the state.
func (r *renderer) before(p *picture, n *graph.Node, port graph.Port, to *graph.Node) *box {
	b := r.state(port)
	if port.Event == "schedule" {
		// One line for each cron, with the expression behind the words.
		if said, crons := r.schedule(n.Flow); slices.Compare(said, crons) != 0 {
			b.Small, b.Hint = strings.Join(said, "\n"), strings.Join(crons, "\n")
		} else {
			b.Small = strings.Join(crons, "\n")
		}
	}
	b.People = catalog.ByPeople(port.Event)
	s := p.box(b)
	for _, l := range others(r.graph.Before(port, to), n) {
		if l.Starts != graph.StartsNo {
			s.People = false
			p.line(p.box(neighbour("before ", l.Node)), s, string(l.Starts))
		}
	}
	return s
}

// schedule says when a workflow's crons run, and gives them as written. A cron
// there are no sure words for is said as written.
func (r *renderer) schedule(w *workflow.Workflow) (said, crons []string) {
	for _, t := range w.Triggers {
		for _, c := range t.Crons {
			text, ok := cron.Describe(r.cfg.Lang, c, r.cfg.Zone)
			if !ok {
				text = c
			}
			said, crons = append(said, text), append(crons, c)
		}
	}
	return said, crons
}

func (r *renderer) state(port graph.Port) box {
	b := box{ID: "state " + port.ID(), Type: "state", Title: i18n.Event(r.cfg.Lang, port.Word()), Tone: catalog.ToneOf(port.Event), Code: port.Event}
	if port.Arg != "" {
		b.Title, b.Small = port.Arg, b.Title
		// A label on an issue is the state itself, so its name says it all.
		if port.Event == "issues.labeled" {
			b.Small = ""
		}
		// A run is the workflow's, said in one: "Release completed".
		if typ, ok := strings.CutPrefix(port.Event, "workflow_run."); ok {
			b.Title, b.Small = i18n.T(r.cfg.Lang, "run."+typ, port.Arg), ""
		}
		// So is a dispatch, by the name its sender gives it.
		if port.Event == catalog.Free {
			b.Title, b.Small = i18n.T(r.cfg.Lang, "dispatch.named", port.Arg), ""
		}
	}
	return b
}

// others leaves out the rule itself. A rule that would start itself runs only
// because its condition lets what it did through, and one that does keeps
// running: what is drawn is the rules it hands an issue on to.
func others(links []graph.Link, n *graph.Node) []graph.Link {
	return slices.DeleteFunc(links, func(l graph.Link) bool { return l.Node == n })
}

func neighbour(side string, n *graph.Node) box {
	return box{ID: side + n.Key, Type: "near", Title: n.Job.Name, Href: n.Key + ".html", Agent: n.Job.Agent}
}

// script marks data up for a script element. json.Marshal escapes < and >, so
// nothing in it can close the element.
func script(v any) (template.JS, error) {
	data, err := json.Marshal(v)
	return template.JS(data), err
}
