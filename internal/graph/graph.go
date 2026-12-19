// Package graph joins workflows through the events between them: what one does
// to an issue is what another starts on.
package graph

import (
	"slices"
	"strings"

	"github.com/boykush/livw/internal/catalog"
	"github.com/boykush/livw/internal/config"
	"github.com/boykush/livw/internal/expr"
	"github.com/boykush/livw/internal/workflow"
)

// Any is the kind of an issue nobody has narrowed down.
const Any = ""

// Port is an event at one end of a workflow.
type Port struct {
	Event string `json:"event"`         // "issues.labeled"; "issues.*" for every activity
	Arg   string `json:"arg,omitempty"` // the label, where the workflow names one
	// Kinds are the kinds of issue this can happen for, Any included.
	Kinds []string `json:"kinds"`
}

// ID names the state a port stands for, shared by every workflow touching it.
func (p Port) ID() string {
	if p.Arg == "" {
		return p.Event
	}
	return p.Event + ":" + p.Arg
}

// Emit is a port a workflow's action raises.
type Emit struct {
	Port
	State bool `json:"state"`
	// Starts says whether a workflow can start on it.
	Starts Starts `json:"starts"`
}

// Starts is whether an event raised by a workflow reaches the next one.
type Starts string

const (
	StartsYes     Starts = "yes"
	StartsNo      Starts = "no" // raised by GITHUB_TOKEN, which starts no run
	StartsUnknown Starts = "unknown"
)

var startsBy = map[workflow.Token]Starts{
	workflow.TokenOther:   StartsYes,
	workflow.TokenActions: StartsNo,
	workflow.TokenUnknown: StartsUnknown,
}

// Node is one rule: a job, with the triggers of its workflow, its own condition
// and what it does. The workflow only gathers rules that share a context.
type Node struct {
	Flow *workflow.Workflow
	Job  *workflow.Job
	// Key names the rule across the site: its file's, then its job's.
	Key string
	In  []Port
	// From are the states an issue has to be in already, whatever starts the
	// workflow: a label its conditions require, or one it takes off.
	From  []Port
	Out   []Emit
	Kinds []string
	// After are the rules this one waits for with needs. It starts when they are
	// done, not on its triggers.
	After []*Node
	// Moves are how the rule changes the labels an issue carries.
	Moves []Move
}

// Move is what a rule does to an issue's labels when one start gets it going.
// Before are the labels the issue is known to carry then: empty when there is
// no reading them, and one Move for each label of an "or".
type Move struct {
	Start       Port
	Before      []string
	Add, Remove []string
}

// Graph is every rule about issues.
type Graph struct {
	Nodes []*Node
	Kinds []string // "label:bug", "type:Bug"
	kinds config.Kinds
}

// Link is another workflow reached through an event.
type Link struct {
	Node   *Node
	Starts Starts
}

const (
	labelPath  = "github.event.label.name"
	labelsPath = "github.event.issue.labels.*.name"
	typePath   = "github.event.issue.type.name"
	typedPath  = "github.event.type.name"
)

// argPath is where the event says what it was about, for the events whose
// subject makes a state of its own.
var argPath = map[string]string{
	"issues.labeled": labelPath, "issues.unlabeled": labelPath,
	"issues.typed": typedPath, "issues.untyped": typedPath,
}

// Build joins the rules that are about issues. A job that does nothing to an
// issue is no rule: one that needs it gets its condition all the same.
func Build(flows []*workflow.Workflow, kinds config.Kinds) *Graph {
	g := &Graph{Kinds: kindIDs(flows, kinds), kinds: kinds}
	for _, w := range flows {
		if !w.AboutIssues() {
			continue
		}
		jobs := map[string]*Node{}
		for _, j := range w.Jobs {
			if acts(j) {
				jobs[j.ID] = g.node(w, j)
				g.Nodes = append(g.Nodes, jobs[j.ID])
			}
		}
		for _, j := range w.Jobs {
			for _, need := range j.Needs {
				if n, up := jobs[j.ID], jobs[need]; n != nil && up != nil {
					n.After = append(n.After, up)
				}
			}
		}
	}
	return g
}

func acts(j *workflow.Job) bool {
	return slices.ContainsFunc(j.Steps, func(s *workflow.Step) bool { return len(s.Actions) > 0 })
}

// Then lists the rules that wait for this one.
func (g *Graph) Then(n *Node) []*Node {
	var out []*Node
	for _, m := range g.Nodes {
		if slices.Contains(m.After, n) {
			out = append(out, m)
		}
	}
	return out
}

// kindIDs takes the labels from the config, and the issue types from the
// conditions too: an issue has one type, so a type always tells issues apart.
func kindIDs(flows []*workflow.Workflow, kinds config.Kinds) []string {
	var out []string
	for _, l := range kinds.Labels {
		out = append(out, "label:"+l)
	}
	types := slices.Clone(kinds.Types)
	for _, w := range flows {
		for _, c := range Conds(w) {
			for _, t := range c.Compared(typePath) {
				if !slices.Contains(types, t) {
					types = append(types, t)
				}
			}
		}
	}
	for _, t := range types {
		out = append(out, "type:"+t)
	}
	return out
}

// Conds lists every condition in a workflow.
func Conds(w *workflow.Workflow) []expr.Expr {
	var out []expr.Expr
	for _, j := range w.Jobs {
		out = append(out, conds(j)...)
	}
	return out
}

func conds(j *workflow.Job) []expr.Expr {
	out := slices.Clone(j.Conds)
	for _, s := range j.Steps {
		out = append(out, s.Cond)
	}
	return out
}

// path is one way through a workflow to something it does.
type path struct {
	conds   []expr.Expr
	actions []workflow.Action
	token   workflow.Token
}

func (g *Graph) node(w *workflow.Workflow, j *workflow.Job) *Node {
	n, kinds := &Node{Flow: w, Job: j, Key: w.Key + "." + j.ID}, g.kinds
	var paths []path
	for _, s := range j.Steps {
		if len(s.Actions) > 0 {
			paths = append(paths, path{append(slices.Clone(j.Conds), s.Cond), s.Actions, s.Token})
		}
	}
	starts := ports(w, j)
	n.Moves = moves(starts, j, kinds)
	for _, kind := range append([]string{Any}, g.Kinds...) {
		for _, start := range starts {
			for _, p := range paths {
				env := &env{start: start, kind: kind, kinds: kinds}
				if !holds(p.conds, env) {
					continue
				}
				n.Kinds = with(n.Kinds, kind)
				n.In = addPort(n.In, start, kind)
				for _, l := range required(p.conds, env) {
					n.From = addPort(n.From, labeled(l), kind)
				}
				for _, a := range p.actions {
					for _, e := range a.Op.Effects {
						leaves := e.Kind == catalog.Unlabel || e.Kind == catalog.Read
						if leaves && e.Arg != "" && !e.Dynamic() && !slices.Contains(kinds.Labels, e.Arg) {
							n.From = addPort(n.From, labeled(e.Arg), kind)
						}
						n.Out = addEmit(n.Out, e, p.token, kind, kinds)
					}
				}
			}
		}
	}
	return n
}

// moves reads, for each start, the labels an issue carries before and after
// the rule. Steps under the same condition run together, so they make one Move.
func moves(starts []Port, j *workflow.Job, kinds config.Kinds) []Move {
	var out []Move
	for _, start := range starts {
		if start.Event == "issues.labeled" && start.Arg == "" {
			continue // the label is any at all, which says nothing of the issue
		}
		var guards []string
		groups := map[string][]*workflow.Step{}
		for _, s := range j.Steps {
			if len(s.Actions) == 0 {
				continue
			}
			if _, ok := groups[s.If]; !ok {
				guards = append(guards, s.If)
			}
			groups[s.If] = append(groups[s.If], s)
		}
		for _, guard := range guards {
			steps := groups[guard]
			conds := append(slices.Clone(j.Conds), steps[0].Cond)
			e := &env{start: start, kind: Any, kinds: kinds}
			if !holds(conds, e) {
				continue
			}
			var known, add, remove []string
			if start.Event == "issues.labeled" && !slices.Contains(kinds.Labels, start.Arg) {
				known = with(known, start.Arg)
			}
			var either []string
			for _, l := range required(conds, e) {
				if decides(conds, e, l, nil) {
					known = with(known, l)
				} else {
					either = append(either, l)
				}
			}
			for _, s := range steps {
				for _, a := range s.Actions {
					for _, ef := range a.Op.Effects {
						if ef.Arg == "" || ef.Dynamic() {
							continue
						}
						switch ef.Kind {
						case catalog.Read:
							known = with(known, ef.Arg)
						case catalog.Label:
							add = with(add, ef.Arg)
						case catalog.Unlabel:
							remove = with(remove, ef.Arg)
						}
					}
				}
			}
			if len(add) == 0 && len(remove) == 0 {
				continue
			}
			if len(either) == 0 {
				out = append(out, Move{start, known, add, remove})
			}
			for _, l := range either {
				out = append(out, Move{start, with(slices.Clone(known), l), add, remove})
			}
		}
	}
	return out
}

// InOrder lists the rules as an issue meets them: from the ones a new issue
// starts, step by step, and then those no chain of events leads to.
func (g *Graph) InOrder() []*Node {
	var out []*Node
	follow := func(n *Node) {
		queue := []*Node{n}
		for len(queue) > 0 {
			n, queue = queue[0], queue[1:]
			if slices.Contains(out, n) {
				continue
			}
			out = append(out, n)
			queue = append(queue, g.Then(n)...)
			for _, e := range n.Out {
				if e.Starts == StartsNo {
					continue
				}
				for _, l := range append(g.Next(e), g.Waiting(e)...) {
					queue = append(queue, l.Node)
				}
			}
		}
	}
	for _, n := range g.Nodes {
		if len(n.After) == 0 && slices.ContainsFunc(n.In, func(p Port) bool { return p.Event == "issues.opened" }) {
			follow(n)
		}
	}
	for _, n := range g.Nodes {
		follow(n)
	}
	return out
}

func labeled(label string) Port { return Port{Event: "issues.labeled", Arg: label} }

// required lists the labels an issue has to carry for the conditions to hold:
// one they cannot hold without, and one of several joined by "or", any of which
// lets them hold. A label that tells kinds of issue apart is no state, so it is
// left out.
func required(conds []expr.Expr, e *env) []string {
	var asked []string
	for _, c := range conds {
		for _, l := range c.Asked(labelsPath) {
			if !slices.Contains(e.kinds.Labels, l) {
				asked = with(asked, l)
			}
		}
	}
	var out []string
	for i, l := range asked {
		others := slices.Delete(slices.Clone(asked), i, i+1)
		if decides(conds, e, l, nil) || len(others) <= maxOthers && eachSet(others, func(have map[string]bool) bool {
			return decides(conds, e, l, have)
		}) {
			out = append(out, l)
		}
	}
	return out
}

// maxOthers bounds how many labels are tried together, each with and without.
const maxOthers = 8

// decides says whether the conditions fail without the label and can hold with
// it, the issue's other labels being as given.
func decides(conds []expr.Expr, e *env, label string, have map[string]bool) bool {
	yes, no := *e, *e
	yes.have, no.have = map[string]bool{}, map[string]bool{}
	for k, v := range have {
		yes.have[k], no.have[k] = v, v
	}
	no.have[strings.ToLower(label)] = false
	if have == nil {
		// With nothing else known, failing without it is enough.
		return !holds(conds, &no)
	}
	yes.have[strings.ToLower(label)] = true
	return !holds(conds, &no) && holds(conds, &yes)
}

// eachSet tries every way an issue can have some of the labels and lack the
// rest, until one satisfies try.
func eachSet(labels []string, try func(map[string]bool) bool) bool {
	for bits := range 1 << len(labels) {
		have := map[string]bool{}
		for i, l := range labels {
			have[strings.ToLower(l)] = bits&(1<<i) != 0
		}
		if try(have) {
			return true
		}
	}
	return false
}

// ports lists what a rule starts on, with one port for each label its
// conditions ask after and one for a label they do not.
func ports(w *workflow.Workflow, j *workflow.Job) []Port {
	var out []Port
	for _, t := range w.Triggers {
		if _, ok := catalog.Events[t.Event]; !ok {
			out = append(out, Port{Event: t.Event})
			continue
		}
		types := t.Types
		if len(types) == 0 {
			types = []string{"*"}
		}
		for _, typ := range types {
			event := t.Event + "." + typ
			for _, c := range conds(j) {
				for _, arg := range c.Compared(argPath[event]) {
					p := Port{Event: event, Arg: arg}
					if !slices.ContainsFunc(out, func(q Port) bool { return q.ID() == p.ID() }) {
						out = append(out, p)
					}
				}
			}
			out = append(out, Port{Event: event})
		}
	}
	return out
}

func holds(conds []expr.Expr, env expr.Env) bool {
	for _, c := range conds {
		if c.Eval(env) == expr.False {
			return false
		}
	}
	return true
}

func addPort(in []Port, p Port, kind string) []Port {
	for i := range in {
		if in[i].ID() == p.ID() {
			in[i].Kinds = with(in[i].Kinds, kind)
			return in
		}
	}
	p.Kinds = []string{kind}
	return append(in, p)
}

// EmitOf is the event an effect raises, and whether there is one.
func EmitOf(e catalog.Effect, token workflow.Token) (Emit, bool) {
	spec := catalog.SpecOf(e.Kind)
	if spec.Event == "" {
		return Emit{}, false
	}
	out := Emit{Port: Port{Event: spec.Event}, State: spec.State, Starts: startsBy[token]}
	if argPath[spec.Event] != "" && !e.Dynamic() {
		out.Arg = e.Arg
	}
	return out, true
}

func addEmit(out []Emit, e catalog.Effect, token workflow.Token, kind string, kinds config.Kinds) []Emit {
	emit, ok := EmitOf(e, token)
	if !ok {
		return out
	}
	if emit.Event == "issues.labeled" && slices.Contains(kinds.Labels, emit.Arg) {
		emit.State = false // says what the issue is, not where it stands
	}
	for i := range out {
		if out[i].ID() == emit.ID() && out[i].Starts == emit.Starts {
			out[i].Kinds = with(out[i].Kinds, kind)
			return out
		}
	}
	emit.Kinds = []string{kind}
	return append(out, emit)
}

// Next lists the rules an event leads to. One that waits for another starts
// when that one is done, so no event leads to it.
func (g *Graph) Next(e Emit) []Link {
	var out []Link
	for _, n := range g.Nodes {
		if len(n.After) == 0 && slices.ContainsFunc(n.In, func(p Port) bool { return meets(e.Port, p) }) {
			out = append(out, Link{n, e.Starts})
		}
	}
	return out
}

// Waiting lists the workflows that act on issues left in a state, once
// something else starts them.
func (g *Graph) Waiting(e Emit) []Link {
	var out []Link
	for _, n := range g.Nodes {
		if slices.ContainsFunc(n.From, func(p Port) bool { return meets(e.Port, p) }) {
			out = append(out, Link{Node: n})
		}
	}
	return out
}

// Before lists the workflows that lead to a port.
func (g *Graph) Before(p Port) []Link {
	var out []Link
	for _, n := range g.Nodes {
		for _, e := range n.Out {
			if meets(e.Port, p) {
				out = append(out, Link{n, e.Starts})
				break
			}
		}
	}
	return out
}

// meets says whether an event raised at one port can start a workflow at
// another. A workflow that names no label starts on any. A label known only at
// run time reaches no workflow that names one: livw does not guess.
func meets(from, to Port) bool {
	event := from.Event == to.Event ||
		strings.HasSuffix(to.Event, ".*") && strings.HasPrefix(from.Event, strings.TrimSuffix(to.Event, "*"))
	if !event || to.Arg != "" && from.Arg != to.Arg {
		return false
	}
	return len(from.Kinds) == 0 || len(to.Kinds) == 0 ||
		slices.ContainsFunc(from.Kinds, func(k string) bool { return slices.Contains(to.Kinds, k) })
}

func with(list []string, v string) []string {
	if slices.Contains(list, v) {
		return list
	}
	return append(list, v)
}

// env answers a condition for one starting event and one kind of issue.
type env struct {
	start Port
	kind  string
	kinds config.Kinds
	// have are the labels the issue is supposed to carry, or not to.
	have map[string]bool
}

func (e *env) Lookup(path string) expr.Value {
	event, action, _ := strings.Cut(e.start.Event, ".")
	switch path {
	case "github.event_name":
		return expr.Str(event)
	case "github.event.action":
		if action != "" && action != "*" {
			return expr.Str(action)
		}
	case "github.event.issue.pull_request":
		if event == "issues" {
			return expr.Null
		}
	case typePath:
		if t, ok := strings.CutPrefix(e.kind, "type:"); ok {
			return expr.Str(t)
		}
	}
	if path == argPath[e.start.Event] && path != "" {
		if e.start.Arg != "" {
			return expr.Str(e.start.Arg)
		}
		return expr.Value{Known: true, Other: true}
	}
	return expr.Value{}
}

func (e *env) Has(path, item string) expr.Tri {
	if path != labelsPath {
		return expr.Unknown
	}
	if has, ok := e.have[strings.ToLower(item)]; ok {
		if has {
			return expr.True
		}
		return expr.False
	}
	if e.start.Event == "issues.labeled" && strings.EqualFold(e.start.Arg, item) {
		return expr.True
	}
	if label, ok := strings.CutPrefix(e.kind, "label:"); ok && slices.Contains(e.kinds.Labels, item) {
		if strings.EqualFold(label, item) {
			return expr.True
		}
		return expr.False
	}
	return expr.Unknown
}
