// Package builder renders a repository's workflows as a static site.
package builder

import (
	"embed"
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

//go:embed templates/*.html templates/*.css templates/*.js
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
	for _, name := range []string{"livw.css", "draw.js", "list.js", "map.js"} {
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
	for _, page := range []string{"index.html", "map.html"} {
		if err := write(page, page, index); err != nil {
			return err
		}
	}
	for _, n := range r.graph.Nodes {
		rule, err := r.rule(n)
		if err != nil {
			return err
		}
		if err := write(filepath.Join("rule", n.Flow.Key+".html"), "rule.html", rule); err != nil {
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

// card is a workflow in the list and a box on the map, which the script draws.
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
	for _, n := range r.graph.InOrder() {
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
	var err error
	v.Data, err = script(map[string]any{"rules": v.Cards, "events": events, "words": r.words()})
	return v, err
}

// words are the ones the drawing script writes.
func (r *renderer) words() map[string]string {
	out := map[string]string{}
	for _, k := range []string{"outside", "fit", "full"} {
		out[k] = i18n.T(r.cfg.Lang, "map."+k)
	}
	return out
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

type actionView struct {
	If, Purpose, Raw, Href string
	Unread, Unsaid         bool
	Does                   []doing
	// Stops are the workflows its token keeps from starting, and Unsure those
	// it may or may not start.
	Stops, Unsure []string
}

type jobView struct {
	ID, Name, If string
	Actions      []actionView
}

type ruleView struct {
	Title, Key, Name, Purpose, File, Href string
	Jobs                                  []jobView
	Data                                  template.JS
}

func (r *renderer) rule(n *graph.Node) (ruleView, error) {
	w := n.Flow
	v := ruleView{Title: r.title(), Key: w.Key, Name: w.Name, Purpose: w.Purpose, File: w.File, Href: r.source.file(w.File)}
	for _, j := range w.Jobs {
		jv := jobView{ID: j.ID, Name: j.Name, If: j.If}
		for _, s := range j.Steps {
			for _, a := range s.Actions {
				av := actionView{If: s.If, Purpose: a.Purpose, Raw: a.Raw, Unread: a.Unread, Unsaid: a.Writes() && a.Purpose == "", Does: r.does(a)}
				if v.Href != "" {
					av.Href = v.Href + "#L" + strconv.Itoa(a.Line)
				}
				for _, e := range a.Op.Effects {
					emit, ok := graph.EmitOf(e, s.Token)
					if !ok {
						continue
					}
					for _, l := range r.graph.Next(emit) {
						switch l.Starts {
						case graph.StartsNo:
							av.Stops = append(av.Stops, l.Node.Flow.Name)
						case graph.StartsUnknown:
							av.Unsure = append(av.Unsure, l.Node.Flow.Name)
						}
					}
				}
				jv.Actions = append(jv.Actions, av)
			}
		}
		v.Jobs = append(v.Jobs, jv)
	}
	var err error
	v.Data, err = script(map[string]any{"picture": r.picture(n), "words": r.words()})
	return v, err
}

// Inputs are the paths an edit reaches the site through.
func (b *Builder) Inputs() []string {
	return []string{filepath.Join(b.Root, workflow.Dir), filepath.Join(b.Root, config.File)}
}
