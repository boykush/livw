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

// box is one shape in a picture: a state an issue is in, a job of the workflow
// the page is about, or a workflow next to it.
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
	// Acts are a job's calls written out, where the picture is the whole page.
	Acts []act `json:"acts,omitempty"`
}

type line struct {
	From string `json:"from"`
	To   string `json:"to"`
	How  string `json:"how"`
	// Test is what the job a line leads to tests before it runs.
	Test *condition `json:"test,omitempty"`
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

// picture draws one workflow from what starts it to what it leaves behind, with
// the workflows one step away at either side.
func (r *renderer) picture(n *graph.Node) picture {
	p := picture{}
	jobs := map[string]*box{}
	for _, j := range n.Flow.Jobs {
		b := box{ID: "job " + j.ID, Type: "job", Title: j.Name}
		for _, s := range j.Steps {
			for _, a := range s.Actions {
				for _, d := range r.does(a) {
					if !slices.Contains(b.Does, d) {
						b.Does = append(b.Does, d)
					}
				}
			}
		}
		if len(b.Does) > 0 {
			jobs[j.ID] = p.box(b)
		}
	}
	for _, j := range n.Flow.Jobs {
		job := jobs[j.ID]
		if job == nil {
			continue
		}
		part := r.graph.Job(n, j)
		after := false
		for _, need := range j.Needs {
			if up := jobs[need]; up != nil {
				p.line(up, job, "yes")
				after = true
			}
		}
		if !after {
			for _, in := range part.In {
				p.line(r.before(&p, n, in), job, "yes")
			}
		}
		for _, from := range part.From {
			p.line(r.before(&p, n, from), job, "from")
		}
		for _, e := range part.Out {
			next, waiting := r.graph.Next(e), r.graph.Waiting(e)
			if !e.State && len(next) == 0 {
				continue
			}
			s := p.box(r.state(e.Port))
			p.line(job, s, "yes")
			for _, l := range next {
				p.line(s, p.box(neighbour("next ", l.Node)), string(e.Starts))
			}
			for _, l := range waiting {
				p.line(s, p.box(neighbour("next ", l.Node)), "from")
			}
		}
	}
	return p
}

// before draws a state the workflow works on, and who puts an issue there.
func (r *renderer) before(p *picture, n *graph.Node, port graph.Port) *box {
	b := r.state(port)
	if port.Event == "schedule" {
		// One line for each cron, with the expression behind the words.
		if said, crons := r.schedule(n.Flow); slices.Compare(said, crons) != 0 {
			b.Small, b.Hint = strings.Join(said, "\n"), strings.Join(crons, "\n")
		} else {
			b.Small = strings.Join(crons, "\n")
		}
	}
	_, b.People = catalog.IssueEvents[strings.Split(port.Event, ".")[0]]
	s := p.box(b)
	for _, l := range r.graph.Before(port) {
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
	b := box{ID: "state " + port.ID(), Type: "state", Title: i18n.Event(r.cfg.Lang, port.Event), Tone: catalog.ToneOf(port.Event), Code: port.Event}
	if port.Arg != "" {
		b.Title, b.Small = port.Arg, b.Title
		// A label on an issue is the state itself, so its name says it all.
		if port.Event == "issues.labeled" {
			b.Small = ""
		}
	}
	return b
}

func neighbour(side string, n *graph.Node) box {
	return box{ID: side + n.Flow.Key, Type: "near", Title: n.Flow.Name, Href: n.Flow.Key + ".html"}
}

// script marks data up for a script element. json.Marshal escapes < and >, so
// nothing in it can close the element.
func script(v any) (template.JS, error) {
	data, err := json.Marshal(v)
	return template.JS(data), err
}
