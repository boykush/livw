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
	"github.com/boykush/livw/internal/codeowners"
	"github.com/boykush/livw/internal/config"
	"github.com/boykush/livw/internal/declare"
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
	workflow.ReadMerges(flows, cfg.DefaultBranch)
	var fatal []error
	for _, p := range problems {
		if p.Fatal {
			fatal = append(fatal, errors.New(p.String()))
		}
	}
	if len(fatal) > 0 {
		return errors.Join(fatal...)
	}
	owners, err := codeowners.Load(b.Root)
	if err != nil {
		return err
	}
	// A declaration livw cannot read is livw check's to report; the site only
	// leaves its owners out.
	decl, _, err := declare.Load(b.Root)
	if err != nil {
		return err
	}
	src, err := sourceOf(b.Root)
	if err != nil {
		return err
	}
	r := &renderer{cfg: cfg, graph: graph.Build(flows, cfg.Kinds), source: src, owners: owners, decl: decl, out: b.OutDir}
	return r.render()
}

type renderer struct {
	cfg    config.Config
	graph  *graph.Graph
	source source
	owners *codeowners.File
	decl   *declare.Declarations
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
	for _, name := range []string{"livw.css", "draw.js", "list.js", "map.js", "flow.js"} {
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
	// A site with no declared Status has no page for it, nor one left behind.
	if lifecycle.States {
		status, err := r.status()
		if err != nil {
			return err
		}
		if err := write("status.html", "status.html", status); err != nil {
			return err
		}
	} else if err := os.Remove(filepath.Join(r.out, "status.html")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// The front page opens on the first rule, so the right pane is never bare.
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
		if err := write(filepath.Join("rule", n.Key+".html"), "rule.html", rule); err != nil {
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
	// States says the site has a Status page, which Status says this is.
	States, Status bool
}

// item is a rule in the list beside the page. Facets is JSON: the values it has
// in each facet.
type item struct {
	Key, Name, Starts, Search, Facets string
	Current, Agent                    bool
}

func (r *renderer) frame(root string, current *graph.Node) (frame, error) {
	f := frame{Root: root, Title: r.cfg.Title, States: len(r.machines()) > 0}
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
		f.Items = append(f.Items, item{c.Key, c.Name, strings.Join(c.Starts, " / "), c.Search, string(data), n == current, c.Agent})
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

// card is a rule as a box on the map, which the script draws.
type card struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	// Flow is the rule's workflow, so the lifecycle can be narrowed to it,
	// and File what the workflow is called there.
	Flow    string       `json:"flow"`
	File    string       `json:"file"`
	Purpose string       `json:"purpose,omitempty"`
	In      []graph.Port `json:"in"`
	From    []graph.Port `json:"from"`
	Out     []graph.Emit `json:"out"`
	Does    []doing      `json:"does"`
	// Guard names what the rule tests, and After the rules it waits for.
	Guard string   `json:"guard,omitempty"`
	After []string `json:"after,omitempty"`
	// Agent says an agent carries the rule out.
	Agent bool `json:"agent,omitempty"`
	// Starts is what the rule's workflow starts on, as on: writes it.
	Starts []string `json:"starts"`
	Kinds  []string `json:"kinds"`
	// Owners are those of the rule's workflow file, as CODEOWNERS writes them.
	Owners []string `json:"owners,omitempty"`
	Search string   `json:"search"`
}

type eventWords struct {
	Text string       `json:"text"`
	Tone catalog.Tone `json:"tone"`
	// Named writes the event with what it is about, where %s is that: the
	// workflow a run is of.
	Named string `json:"named,omitempty"`
	// People says a person raises it, as the rule's page draws it.
	People bool `json:"people,omitempty"`
}

type lifecycleView struct {
	frame
	Kinds, Starts, Flows, Owners []option
	Data                         template.JS
}

// statusView is the Status of each declared Project.
type statusView struct {
	frame
	Machines []machine
	Data     template.JS
}

func (r *renderer) status() (statusView, error) {
	around, err := r.frame("", nil)
	if err != nil {
		return statusView{}, err
	}
	around.Status = true
	v := statusView{frame: around}
	var flows []flowData
	v.Machines, flows = r.machinesAndFlows()
	v.Data, err = script(map[string]any{"flows": flows, "words": r.words()})
	return v, err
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
	// A port is said by its event, narrowed to the case it stands for: a
	// merge, a comment on a pull request.
	word := func(p graph.Port) {
		event := p.Event
		w := eventWords{i18n.Event(lang, p.Word()), catalog.ToneOf(event), "", catalog.ByPeople(event)}
		if typ, ok := strings.CutPrefix(event, "workflow_run."); ok {
			w.Named = i18n.T(lang, "run."+typ)
		}
		if event == catalog.Free {
			w.Named = i18n.T(lang, "dispatch.named")
		}
		events[p.Word()] = w
	}
	for _, k := range r.graph.Kinds {
		_, name, _ := strings.Cut(k, ":")
		v.Kinds = append(v.Kinds, option{Value: k, Text: name})
	}
	for _, n := range r.graph.InOrder() {
		c := r.card(n)
		if o := (option{Value: c.Flow, Text: c.File}); !slices.Contains(v.Flows, o) {
			v.Flows = append(v.Flows, o)
		}
		for _, who := range c.Owners {
			if o := (option{Value: who, Text: who}); !slices.Contains(v.Owners, o) {
				v.Owners = append(v.Owners, o)
			}
		}
		for _, p := range n.In {
			word(p)
			o := option{Value: p.Event, Text: i18n.Event(lang, p.Event)}
			if !slices.Contains(v.Starts, o) {
				v.Starts = append(v.Starts, o)
			}
		}
		for _, p := range n.From {
			word(p)
		}
		for _, e := range n.Out {
			word(e.Port)
		}
		cards = append(cards, c)
	}
	v.Data, err = script(map[string]any{"rules": cards, "events": events, "words": r.words()})
	return v, err
}

// words are the ones the drawing script writes.
func (r *renderer) words() map[string]string {
	out := map[string]string{}
	for _, k := range []string{"outside", "fit", "full", "stops", "unknown", "approval", "written"} {
		out[k] = i18n.T(r.cfg.Lang, "map."+k)
	}
	for _, k := range []string{"if", "then"} {
		out[k] = i18n.T(r.cfg.Lang, "part."+k)
	}
	out["agent"] = i18n.T(r.cfg.Lang, "rule.agent")
	out["may"] = i18n.T(r.cfg.Lang, "rule.may")
	out["unsaid"] = i18n.T(r.cfg.Lang, "rule.unsaid")
	out["hand"] = i18n.T(r.cfg.Lang, "state.hand")
	out["undeclared"] = i18n.T(r.cfg.Lang, "state.undeclared")
	return out
}

func (r *renderer) card(n *graph.Node) card {
	j := n.Job
	c := card{Key: n.Key, Name: j.Name, Flow: n.Flow.Key, File: filepath.Base(n.Flow.File), Purpose: j.Purpose, In: n.In, From: n.From, Out: n.Out, Kinds: n.Kinds, Guard: r.guard(j.If), Agent: j.Agent}
	for _, up := range n.After {
		c.After = append(c.After, up.Key)
	}
	c.Starts = r.triggers(n.Flow)
	// A push read as a merge tests the merge as surely as an if: would.
	if len(n.After) == 0 && slices.ContainsFunc(n.Flow.Triggers, func(t workflow.Trigger) bool { return t.Merge }) {
		merged := i18n.T(r.cfg.Lang, "prop.pr-merged")
		if c.Guard == "" {
			c.Guard = merged
		} else if !slices.Contains(strings.Split(c.Guard, i18n.T(r.cfg.Lang, "list.sep")), merged) {
			c.Guard = merged + i18n.T(r.cfg.Lang, "list.sep") + c.Guard
		}
	}
	c.Owners = r.owners.Owners(n.Flow.File)
	words := append([]string{c.Name, c.Purpose, n.Flow.Name, n.Flow.File, j.If}, c.Starts...)
	words = append(words, c.Owners...)
	if c.Agent {
		words = append(words, i18n.T(r.cfg.Lang, "rule.agent"))
	}
	_, crons := r.schedule(n.Flow)
	words = append(words, crons...)
	for _, p := range n.In {
		words = append(words, p.Event, p.Arg)
	}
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
	c.Search = strings.Join(slices.DeleteFunc(words, func(w string) bool { return w == "" }), "\n")
	return c
}

// triggers says what a rule's workflow starts on, as its on: writes it: what
// the condition narrows it to is the condition's to say.
func (r *renderer) triggers(w *workflow.Workflow) []string {
	lang := r.cfg.Lang
	var out []string
	for _, t := range w.Triggers {
		if t.Event == "schedule" {
			said, _ := r.schedule(w)
			out = append(out, strings.TrimSpace(i18n.Event(lang, t.Event)+" "+strings.Join(said, ", ")))
			continue
		}
		if t.Merge {
			out = append(out, i18n.Event(lang, "pull_request.merged"))
			continue
		}
		// A run is said with the workflow it is of: "Release completed".
		if t.Event == "workflow_run" && len(t.Workflows) > 0 {
			for _, typ := range graph.RunTypes(t) {
				for _, name := range t.Workflows {
					out = append(out, i18n.T(lang, "run."+typ, name))
				}
			}
			continue
		}
		// A dispatch is said with the name its sender gives it.
		if t.Event == catalog.Free && len(t.Types) > 0 {
			for _, name := range t.Types {
				out = append(out, i18n.T(lang, "dispatch.named", name))
			}
			continue
		}
		types := catalog.TypesOf(t.Event, t.Types)
		if len(types) == 0 || t.Event == "workflow_run" {
			out = append(out, i18n.Event(lang, t.Event))
			continue
		}
		for _, typ := range types {
			out = append(out, i18n.Event(lang, t.Event+"."+typ))
		}
	}
	return out
}

// does puts an action into words: its effects, or that there was no reading it.
func (r *renderer) does(a workflow.Action) []doing {
	if a.Unread {
		return []doing{{"unread", catalog.Gray, i18n.T(r.cfg.Lang, "kind.unread"), ""}}
	}
	var out []doing
	for _, e := range a.Op.Effects {
		d := r.doing(e)
		if e.Kind == catalog.Option {
			d.Text = a.Op.Field // the option says nothing without its field
		}
		out = append(out, d)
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
	Href    string     `json:"href,omitempty"`
	Unsaid  bool       `json:"unsaid,omitempty"`
	// May marks a call the agent is allowed, not bound, to make.
	May  bool    `json:"may,omitempty"`
	Does []doing `json:"does"`
	// Stops are the rules its token keeps from starting, Unsure those it
	// may or may not start, and Held those it starts once someone approves
	// the run.
	Stops  []string `json:"stops,omitempty"`
	Unsure []string `json:"unsure,omitempty"`
	Held   []string `json:"held,omitempty"`
}

type ruleView struct {
	frame
	Key, Name, Purpose, File, Href string
	Agent                          bool
	Owners                         []owner
	Relies                         []owned
	Data                           template.JS
}

func (r *renderer) rule(n *graph.Node, root string) (ruleView, error) {
	w, j := n.Flow, n.Job
	around, err := r.frame(root, n)
	if err != nil {
		return ruleView{}, err
	}
	file := r.source.file(w.File)
	v := ruleView{frame: around, Key: n.Key, Name: j.Name, Purpose: j.Purpose, Agent: j.Agent, File: filepath.Base(w.File), Href: file,
		Owners: r.ownersOf(w.File), Relies: r.relies(n)}
	if file != "" {
		v.Href = file + "#L" + strconv.Itoa(j.Line)
	}
	p := r.picture(n)
	for _, b := range p.Boxes {
		if b.Type == "near" && root == "" {
			b.Href = "rule/" + b.Href
		}
	}
	// The picture is the whole page, so it carries what the rule tests and what
	// each of its calls is for, not only their names.
	for _, b := range p.Boxes {
		if b.ID == "job "+j.ID {
			b.Test, b.Acts = r.condition(j.If), r.acts(file, n)
		}
	}
	v.Data, err = script(map[string]any{"picture": p, "words": r.words()})
	return v, err
}

// acts writes out the calls a rule makes.
func (r *renderer) acts(file string, n *graph.Node) []act {
	j := n.Job
	var out []act
	for _, s := range j.Steps {
		for _, a := range s.Actions {
			av := act{If: r.condition(s.If), Purpose: a.Purpose, Unsaid: a.Writes() && a.Purpose == "", May: a.May, Does: r.does(a)}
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
				for _, l := range others(r.graph.Next(emit), n) {
					switch l.Starts {
					case graph.StartsNo:
						av.Stops = append(av.Stops, l.Node.Job.Name)
					case graph.StartsUnknown:
						av.Unsure = append(av.Unsure, l.Node.Job.Name)
					case graph.StartsApproval:
						av.Held = append(av.Held, l.Node.Job.Name)
					}
				}
			}
			out = append(out, av)
		}
	}
	return out
}

// Inputs are the paths an edit reaches the site through: the workflows, with the
// actions and declarations beside them, the config, and CODEOWNERS.
func (b *Builder) Inputs() []string {
	in := []string{filepath.Join(b.Root, filepath.Dir(workflow.Dir)), filepath.Join(b.Root, config.File)}
	for _, p := range codeowners.Places {
		in = append(in, filepath.Join(b.Root, filepath.FromSlash(p)))
	}
	return in
}
