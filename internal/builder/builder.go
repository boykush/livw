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
	lifecycle, err := r.lifecycle()
	if err != nil {
		return err
	}
	if err := write("map.html", "map.html", lifecycle); err != nil {
		return err
	}
	// The front page opens on the first workflow, so the right pane is never bare.
	home := ruleView{frame: r.frame("", nil)}
	if order := r.graph.InOrder(); len(order) > 0 {
		if home, err = r.rule(order[0], ""); err != nil {
			return err
		}
	}
	home.Home = true
	if err := write("index.html", "rule.html", home); err != nil {
		return err
	}
	for _, n := range r.graph.Nodes {
		rule, err := r.rule(n, "../")
		if err != nil {
			return err
		}
		if err := write(filepath.Join("rule", n.Flow.Key+".html"), "rule.html", rule); err != nil {
			return err
		}
	}
	return nil
}

// frame is what every page has around its content.
type frame struct {
	// Root leads from the page to the site's top directory.
	Root, Title string
	Items       []item
	Facets      []facet
	Home, Map   bool
}

// item is a workflow in the list beside the page.
type item struct {
	Key, Name, Starts, Search string
	// On and Labels are what the facets match, one value a line.
	Triggers, Labels string
	Current          bool
}

// facet narrows the list by one property of a workflow.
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

func (r *renderer) frame(root string, current *graph.Node) frame {
	f := frame{Root: root, Title: r.cfg.Title}
	if f.Title == "" {
		f.Title = r.source.Repo
	}
	on := facet{Name: "trigger", Text: i18n.T(r.cfg.Lang, "filter.start")}
	label := facet{Name: "label", Text: i18n.T(r.cfg.Lang, "filter.label")}
	for _, n := range r.graph.InOrder() {
		c := r.card(n)
		var events []string
		for _, p := range n.In {
			if !slices.Contains(events, p.Event) {
				events = append(events, p.Event)
				on.count(p.Event, i18n.Event(r.cfg.Lang, p.Event))
			}
		}
		labels := c.labels()
		for _, l := range labels {
			label.count(l, l)
		}
		f.Items = append(f.Items, item{
			Key: c.Key, Name: c.Name, Starts: strings.Join(c.starts, " / "), Search: c.Search,
			Triggers: strings.Join(events, "\n"), Labels: strings.Join(labels, "\n"), Current: n == current,
		})
	}
	for _, x := range []facet{on, label} {
		if len(x.Options) > 0 {
			f.Facets = append(f.Facets, x)
		}
	}
	return f
}

// option is one choice of a filter.
type option struct {
	Value, Text string
	Count       int
}

// doing is one change an operation makes, in words.
type doing struct {
	Kind catalog.Kind `json:"kind"`
	Tone catalog.Tone `json:"tone"`
	Text string       `json:"text"`
	Arg  string       `json:"arg,omitempty"`
}

// card is a workflow as a box on the map, which the script draws.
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
	starts  []string
}

// labels are those the workflow starts on, looks for, adds or removes, and the
// kinds of issue it applies to.
func (c card) labels() []string {
	var out []string
	add := func(l string) {
		if l != "" && !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	for _, p := range slices.Concat(c.In, c.From) {
		if strings.HasSuffix(p.Event, "labeled") {
			add(p.Arg)
		}
	}
	for _, d := range c.Does {
		if d.Kind == catalog.Label || d.Kind == catalog.Unlabel {
			add(d.Arg)
		}
	}
	for _, k := range c.Kinds {
		if l, ok := strings.CutPrefix(k, "label:"); ok {
			add(l)
		}
	}
	return out
}

type eventWords struct {
	Text string       `json:"text"`
	Tone catalog.Tone `json:"tone"`
}

type lifecycleView struct {
	frame
	Kinds, Starts, Does []option
	Data                template.JS
}

func (r *renderer) lifecycle() (lifecycleView, error) {
	lang := r.cfg.Lang
	v := lifecycleView{frame: r.frame("", nil)}
	v.Map = true
	cards := []card{}
	events := map[string]eventWords{}
	word := func(event string) {
		events[event] = eventWords{i18n.Event(lang, event), catalog.ToneOf(event)}
	}
	for _, k := range r.graph.Kinds {
		_, name, _ := strings.Cut(k, ":")
		v.Kinds = append(v.Kinds, option{Value: k, Text: name})
	}
	did := map[catalog.Kind]bool{}
	for _, n := range r.graph.InOrder() {
		c := r.card(n)
		for _, p := range n.In {
			word(p.Event)
			o := option{Value: p.Event, Text: i18n.Event(lang, p.Event)}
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
		cards = append(cards, c)
	}
	for _, k := range catalog.Kinds {
		if did[k] {
			v.Does = append(v.Does, option{Value: string(k), Text: i18n.T(lang, "kind."+string(k))})
		}
	}
	var err error
	v.Data, err = script(map[string]any{"rules": cards, "events": events, "words": r.words()})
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
		c.starts = append(c.starts, strings.TrimSpace(i18n.Event(lang, p.Event)+" "+p.Arg))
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
	frame
	Key, Name, Purpose, File, Href string
	Jobs                           []jobView
	Data                           template.JS
}

func (r *renderer) rule(n *graph.Node, root string) (ruleView, error) {
	w := n.Flow
	v := ruleView{frame: r.frame(root, n), Key: w.Key, Name: w.Name, Purpose: w.Purpose, File: filepath.Base(w.File), Href: r.source.file(w.File)}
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
	p := r.picture(n)
	for _, b := range p.Boxes {
		if b.Type == "near" && root == "" {
			b.Href = "rule/" + b.Href
		}
	}
	var err error
	v.Data, err = script(map[string]any{"picture": p, "words": r.words()})
	return v, err
}

// Inputs are the paths an edit reaches the site through.
func (b *Builder) Inputs() []string {
	return []string{filepath.Join(b.Root, workflow.Dir), filepath.Join(b.Root, config.File)}
}
