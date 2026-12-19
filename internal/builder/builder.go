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
	home := ruleView{frame: lifecycle.frame}
	if order := r.graph.InOrder(); len(order) > 0 {
		if home, err = r.rule(order[0], ""); err != nil {
			return err
		}
	}
	home.Map = false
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

// item is a workflow in the list beside the page. Facets is JSON: the values it
// has in each facet.
type item struct {
	Key, Name, Starts, Search, Facets string
	Current                           bool
}

func (r *renderer) frame(root string, current *graph.Node) (frame, error) {
	f := frame{Root: root, Title: r.cfg.Title}
	if f.Title == "" {
		f.Title = r.source.Repo
	}
	facets, values := r.facets()
	f.Facets = facets
	for _, n := range r.graph.InOrder() {
		c := r.card(n)
		data, err := json.Marshal(values[n])
		if err != nil {
			return f, err
		}
		f.Items = append(f.Items, item{c.Key, c.Name, strings.Join(c.starts, " / "), c.Search, string(data), n == current})
	}
	return f, nil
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
	// Jobs are the ones that do something to an issue, each with what it tests:
	// an `if:` is a job's, so the box says whose it is.
	Jobs   []cardJob `json:"jobs"`
	Kinds  []string  `json:"kinds"`
	Search string    `json:"search"`
	starts []string
}

type cardJob struct {
	Name  string  `json:"name"`
	Guard string  `json:"guard,omitempty"`
	Does  []doing `json:"does"`
}

type eventWords struct {
	Text string       `json:"text"`
	Tone catalog.Tone `json:"tone"`
}

type lifecycleView struct {
	frame
	Kinds, Starts []option
	Data          template.JS
}

func (r *renderer) lifecycle() (lifecycleView, error) {
	lang := r.cfg.Lang
	around, err := r.frame("", nil)
	if err != nil {
		return lifecycleView{}, err
	}
	around.Map = true
	v := lifecycleView{frame: around}
	cards := []card{}
	events := map[string]eventWords{}
	word := func(event string) {
		events[event] = eventWords{i18n.Event(lang, event), catalog.ToneOf(event)}
	}
	for _, k := range r.graph.Kinds {
		_, name, _ := strings.Cut(k, ":")
		v.Kinds = append(v.Kinds, option{Value: k, Text: name})
	}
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
		cards = append(cards, c)
	}
	v.Data, err = script(map[string]any{"rules": cards, "events": events, "words": r.words()})
	return v, err
}

// words are the ones the drawing script writes.
func (r *renderer) words() map[string]string {
	out := map[string]string{}
	for _, k := range []string{"outside", "fit", "full", "stops", "unknown"} {
		out[k] = i18n.T(r.cfg.Lang, "map."+k)
	}
	out["unsaid"] = i18n.T(r.cfg.Lang, "rule.unsaid")
	return out
}

func (r *renderer) card(n *graph.Node) card {
	lang := r.cfg.Lang
	c := card{Key: n.Flow.Key, Name: n.Flow.Name, Purpose: n.Flow.Purpose, In: n.In, From: n.From, Out: n.Out, Kinds: n.Kinds}
	words := []string{c.Name, c.Purpose, n.Flow.File}
	for _, p := range n.In {
		words = append(words, i18n.Event(lang, p.Event), p.Event, p.Arg)
		start := i18n.Event(lang, p.Event) + " " + p.Arg
		if p.Event == "schedule" {
			said, crons := r.schedule(n.Flow)
			words = append(append(words, said...), crons...)
			start += strings.Join(said, ", ")
		}
		c.starts = append(c.starts, strings.TrimSpace(start))
	}
	for _, j := range n.Flow.Jobs {
		words = append(words, j.Name, j.If)
		job := cardJob{Name: j.Name, Guard: r.guard(j.If)}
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
					if !slices.Contains(job.Does, d) {
						job.Does = append(job.Does, d)
					}
				}
			}
		}
		if len(job.Does) > 0 {
			c.Jobs = append(c.Jobs, job)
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

// act is one call a job makes, as its box in the picture writes it out.
type act struct {
	If      *condition `json:"if,omitempty"`
	Purpose string     `json:"purpose,omitempty"`
	Raw     string     `json:"raw"`
	Href    string     `json:"href,omitempty"`
	Unsaid  bool       `json:"unsaid,omitempty"`
	Does    []doing    `json:"does"`
	// Stops are the workflows its token keeps from starting, and Unsure those
	// it may or may not start.
	Stops  []string `json:"stops,omitempty"`
	Unsure []string `json:"unsure,omitempty"`
}

type ruleView struct {
	frame
	Key, Name, Purpose, File, Href string
	Data                           template.JS
}

func (r *renderer) rule(n *graph.Node, root string) (ruleView, error) {
	w := n.Flow
	around, err := r.frame(root, n)
	if err != nil {
		return ruleView{}, err
	}
	v := ruleView{frame: around, Key: w.Key, Name: w.Name, Purpose: w.Purpose, File: filepath.Base(w.File), Href: r.source.file(w.File)}
	p := r.picture(n)
	for _, b := range p.Boxes {
		if b.Type == "near" && root == "" {
			b.Href = "rule/" + b.Href
		}
	}
	// The picture is the whole page, so it carries what a job tests and what
	// each of its calls is for, not only their names.
	for _, j := range w.Jobs {
		id := "job " + j.ID
		for _, b := range p.Boxes {
			if b.ID == id {
				b.Acts = r.acts(v.Href, j)
			}
		}
		for i, l := range p.Lines {
			if l.To == id && l.How == "yes" {
				p.Lines[i].Test = r.condition(j.If)
			}
		}
	}
	v.Data, err = script(map[string]any{"picture": p, "words": r.words()})
	return v, err
}

// acts writes out the calls a job makes.
func (r *renderer) acts(file string, j *workflow.Job) []act {
	var out []act
	for _, s := range j.Steps {
		for _, a := range s.Actions {
			av := act{If: r.condition(s.If), Purpose: a.Purpose, Raw: a.Raw, Unsaid: a.Writes() && a.Purpose == "", Does: r.does(a)}
			href := file
			if a.File != "" {
				href = r.source.file(a.File)
			}
			if href != "" {
				av.Href = href + "#L" + strconv.Itoa(a.Line)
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
			out = append(out, av)
		}
	}
	return out
}

// Inputs are the paths an edit reaches the site through: the workflows, with the
// actions beside them, and the config.
func (b *Builder) Inputs() []string {
	return []string{filepath.Join(b.Root, filepath.Dir(workflow.Dir)), filepath.Join(b.Root, config.File)}
}
