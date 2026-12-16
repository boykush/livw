// Package builder renders a repository's workflows as a static site.
package builder

import (
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/boykush/livw/internal/catalog"
	"github.com/boykush/livw/internal/config"
	"github.com/boykush/livw/internal/graph"
	"github.com/boykush/livw/internal/i18n"
	"github.com/boykush/livw/internal/workflow"
)

//go:embed templates/*.html templates/livw.css templates/livw.js
var files embed.FS

// Builder turns the workflows under Root into a site at OutDir.
type Builder struct {
	Root   string
	OutDir string
}

// Build renders the site. An annotation livw cannot read stops it: a rule
// missing from the page would read as a rule the team does not have.
func (b *Builder) Build() error {
	cfg, err := config.Load(filepath.Join(b.Root, config.File))
	if err != nil {
		return err
	}
	flows, problems, err := workflow.Load(b.Root)
	if err != nil {
		return err
	}
	var fatal []error
	for _, p := range problems {
		if p.Fatal {
			fatal = append(fatal, errors.New(p.String()))
		}
	}
	if len(fatal) > 0 {
		return errors.Join(fatal...)
	}
	r := &renderer{cfg: cfg, graph: graph.Build(flows, cfg.Kinds), source: sourceOf(b.Root), out: b.OutDir}
	return r.render()
}

type renderer struct {
	cfg    config.Config
	graph  *graph.Graph
	source source
	out    string
}

func (r *renderer) render() error {
	tmpl, err := template.New("").Funcs(template.FuncMap{
		"t": func(key string) string { return i18n.T(r.cfg.Lang, key) },
	}).ParseFS(files, "templates/*.html")
	if err != nil {
		return err
	}
	// Only livw's own directory is cleared, so a page of a deleted workflow goes.
	if err := os.RemoveAll(filepath.Join(r.out, "rule")); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(r.out, "rule"), 0o755); err != nil {
		return err
	}
	for _, name := range []string{"livw.css", "livw.js"} {
		data, err := files.ReadFile("templates/" + name)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(r.out, name), data, 0o644); err != nil {
			return err
		}
	}
	write := func(name, tmplName string, view any) error {
		f, err := os.Create(filepath.Join(r.out, name))
		if err != nil {
			return err
		}
		return errors.Join(tmpl.ExecuteTemplate(f, tmplName, view), f.Close())
	}
	index, err := r.index()
	if err != nil {
		return err
	}
	if err := write("index.html", "index.html", index); err != nil {
		return err
	}
	for _, n := range r.graph.Nodes {
		if err := write(filepath.Join("rule", n.Flow.Key+".html"), "rule.html", r.rule(n)); err != nil {
			return err
		}
	}
	return nil
}

func (r *renderer) title() string {
	if r.cfg.Title != "" {
		return r.cfg.Title
	}
	return i18n.T(r.cfg.Lang, "site.title")
}

// option is one choice of a filter.
type option struct{ Value, Text string }

// doing is one change an operation makes, in words.
type doing struct {
	Kind catalog.Kind `json:"kind"`
	Tone catalog.Tone `json:"tone"`
	Text string       `json:"text"`
	Arg  string       `json:"arg,omitempty"`
}

// card is a rule in the list and a box on the map, which the script draws.
type card struct {
	Key     string       `json:"key"`
	Name    string       `json:"name"`
	Purpose string       `json:"purpose,omitempty"`
	In      []graph.Port `json:"in"`
	From    []graph.Port `json:"from"`
	Out     []graph.Emit `json:"out"`
	Does    []doing      `json:"does"`
	Kinds   []string     `json:"kinds"`
	Search  string       `json:"search"`
	Starts  []startView  `json:"-"`
}

type startView struct{ Text, Arg, Tone, Code string }

type eventWords struct {
	Text string       `json:"text"`
	Tone catalog.Tone `json:"tone"`
}

type indexView struct {
	Title, Repo         string
	Cards               []card
	Kinds, Starts, Does []option
	Data                template.JS
}

func (r *renderer) index() (indexView, error) {
	lang := r.cfg.Lang
	v := indexView{Title: r.title(), Repo: r.source.Repo}
	events := map[string]eventWords{}
	word := func(event string) {
		events[event] = eventWords{i18n.Event(lang, event), catalog.ToneOf(event)}
	}
	for _, k := range r.graph.Kinds {
		_, name, _ := strings.Cut(k, ":")
		v.Kinds = append(v.Kinds, option{k, name})
	}
	did := map[catalog.Kind]bool{}
	for _, n := range r.graph.Nodes {
		c := r.card(n)
		for _, p := range n.In {
			word(p.Event)
			o := option{p.Event, i18n.Event(lang, p.Event)}
			if !slices.Contains(v.Starts, o) {
				v.Starts = append(v.Starts, o)
			}
		}
		for _, p := range n.From {
			word(p.Event)
		}
		for _, e := range n.Out {
			word(e.Event)
		}
		for _, d := range c.Does {
			did[d.Kind] = true
		}
		v.Cards = append(v.Cards, c)
	}
	for _, k := range catalog.Kinds {
		if did[k] {
			v.Does = append(v.Does, option{string(k), i18n.T(lang, "kind."+string(k))})
		}
	}
	// json.Marshal escapes < and >, so the data cannot close its script element.
	data, err := json.Marshal(map[string]any{
		"rules": v.Cards, "events": events,
		"words": map[string]string{
			"outside": i18n.T(lang, "map.outside"), "fit": i18n.T(lang, "map.fit"), "full": i18n.T(lang, "map.full"),
		},
	})
	v.Data = template.JS(data)
	return v, err
}

func (r *renderer) card(n *graph.Node) card {
	lang := r.cfg.Lang
	c := card{Key: n.Flow.Key, Name: n.Flow.Name, Purpose: n.Flow.Purpose, In: n.In, From: n.From, Out: n.Out, Kinds: n.Kinds}
	words := []string{c.Name, c.Purpose, n.Flow.File}
	for _, p := range n.In {
		words = append(words, i18n.Event(lang, p.Event), p.Event, p.Arg)
		c.Starts = append(c.Starts, r.start(p))
	}
	for _, j := range n.Flow.Jobs {
		words = append(words, j.Name, j.If)
		for _, s := range j.Steps {
			if len(s.Actions) == 0 {
				continue
			}
			words = append(words, s.Name, s.If)
			for _, a := range s.Actions {
				words = append(words, a.Raw, a.Purpose)
				for _, d := range r.does(a) {
					words = append(words, d.Text, d.Arg)
					if !slices.Contains(c.Does, d) {
						c.Does = append(c.Does, d)
					}
				}
			}
		}
	}
	c.Search = strings.Join(slices.DeleteFunc(words, func(w string) bool { return w == "" }), "\n")
	return c
}

func (r *renderer) start(p graph.Port) startView {
	return startView{i18n.Event(r.cfg.Lang, p.Event), p.Arg, string(catalog.ToneOf(p.Event)), p.Event}
}

// does puts an action into words: its effects, or that there was no reading it.
func (r *renderer) does(a workflow.Action) []doing {
	if a.Unread {
		return []doing{{"unread", catalog.Gray, i18n.T(r.cfg.Lang, "kind.unread"), ""}}
	}
	var out []doing
	for _, e := range a.Op.Effects {
		out = append(out, r.doing(e))
	}
	return out
}

func (r *renderer) doing(e catalog.Effect) doing {
	return doing{e.Kind, catalog.SpecOf(e.Kind).Tone, i18n.T(r.cfg.Lang, "kind."+string(e.Kind)), e.Arg}
}

type linkView struct{ Name, Href string }

type triggerView struct {
	startView
	Crons  []string
	Before []linkView
	People bool
}

type nextView struct {
	startView
	Links  []linkView
	Waits  []linkView
	Starts graph.Starts
}

type actionView struct {
	Step, If, Purpose, Raw string
	Surface                catalog.Surface
	Href                   string
	Line                   int
	Unread, Unsaid         bool
	Does                   []doing
	Next                   []nextView
}

type jobView struct {
	Name    string
	If      string
	Actions []actionView
}

type ruleView struct {
	Title, Name, Purpose, File, Href string
	Triggers                         []triggerView
	From                             []startView
	Jobs                             []jobView
}

func (r *renderer) rule(n *graph.Node) ruleView {
	w := n.Flow
	v := ruleView{Title: r.title(), Name: w.Name, Purpose: w.Purpose, File: w.File, Href: r.source.file(w.File)}
	for _, p := range n.In {
		t := triggerView{startView: r.start(p)}
		_, t.People = catalog.IssueEvents[strings.Split(p.Event, ".")[0]]
		for _, l := range r.graph.Before(p) {
			if l.Starts != graph.StartsNo {
				t.Before = append(t.Before, linkView{l.Node.Flow.Name, l.Node.Flow.Key + ".html"})
			}
		}
		for _, trig := range w.Triggers {
			if trig.Event == p.Event {
				t.Crons = trig.Crons
			}
		}
		v.Triggers = append(v.Triggers, t)
	}
	for _, p := range n.From {
		if !slices.ContainsFunc(n.In, func(in graph.Port) bool { return in.ID() == p.ID() }) {
			v.From = append(v.From, r.start(p))
		}
	}
	for _, j := range w.Jobs {
		jv := jobView{Name: j.Name, If: j.If}
		for _, s := range j.Steps {
			for _, a := range s.Actions {
				av := actionView{Step: s.Name, If: s.If, Purpose: a.Purpose, Raw: a.Raw, Surface: a.Op.Surface, Line: a.Line,
					Unread: a.Unread, Unsaid: a.Writes() && a.Purpose == "", Does: r.does(a)}
				if href := r.source.file(w.File); href != "" {
					av.Href = href + "#L" + strconv.Itoa(a.Line)
				}
				for _, e := range a.Op.Effects {
					emit, ok := graph.EmitOf(e, s.Token)
					if !ok {
						continue
					}
					nv := nextView{startView: r.start(emit.Port), Starts: emit.Starts}
					for _, l := range r.graph.Next(emit) {
						nv.Links = append(nv.Links, linkView{l.Node.Flow.Name, l.Node.Flow.Key + ".html"})
					}
					for _, l := range r.graph.Waiting(emit) {
						if link := (linkView{l.Node.Flow.Name, l.Node.Flow.Key + ".html"}); !slices.Contains(nv.Links, link) {
							nv.Waits = append(nv.Waits, link)
						}
					}
					if len(nv.Links) > 0 || emit.State {
						av.Next = append(av.Next, nv)
					}
				}
				jv.Actions = append(jv.Actions, av)
			}
		}
		v.Jobs = append(v.Jobs, jv)
	}
	return v
}

// Inputs are the paths an edit reaches the site through.
func (b *Builder) Inputs() []string {
	return []string{filepath.Join(b.Root, workflow.Dir), filepath.Join(b.Root, config.File)}
}
