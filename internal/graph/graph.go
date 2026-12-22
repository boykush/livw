// Package graph joins workflows through the events between them: what one does
// to an issue is what another starts on.
package graph

import (
	"maps"
	"slices"
	"strconv"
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
	// Only narrows the event to the case a rule starts on, or an operation
	// raises: a merge or a closing without one, a comment on a pull request or
	// on an issue. Empty is every case. See catalog.OnlyMerged and the rest.
	Only string `json:"only,omitempty"`
	// Target marks a pull request's activity a workflow sees as
	// pull_request_target: the same activity of the same pull request, run in
	// the context of its base.
	Target bool `json:"target,omitempty"`
	// push marks a pull request's merge read from the push to the default
	// branch: the event the workflow sees is the push.
	push bool
}

// merged is where a pull request's merge is drawn, whether a rule starts on its
// closing and tests that it was merged or on the push of the merge.
const merged = "pull_request.closed"

// ID names the state a port stands for, shared by every workflow touching it.
func (p Port) ID() string {
	if p.Arg == "" {
		return p.Word()
	}
	return p.Word() + ":" + p.Arg
}

// Word is what the site's words for the port are found by: its event, with
// the case it is narrowed to.
func (p Port) Word() string {
	if p.Only == "" {
		return p.Event
	}
	return p.Event + "#" + p.Only
}

// Emit is a port a workflow's action raises.
type Emit struct {
	Port
	State bool `json:"state"`
	// Starts says whether a workflow can start on it.
	Starts Starts `json:"starts"`
	// Not are the rules whose start the event meets but whose conditions it
	// cannot, by what the rule raising it writes out: the lifecycle leaves
	// them out.
	Not []string `json:"not,omitempty"`
	// Values are what the rule raising it writes out, by the path a condition
	// reads them at: the assignee, the reason for a close. The lifecycle draws
	// the event with them apart where they keep a rule in Not from starting.
	Values map[string]string `json:"values,omitempty"`
}

// Starts is whether an event raised by a workflow reaches the next one.
type Starts string

const (
	StartsYes     Starts = "yes"
	StartsNo      Starts = "no" // raised by GITHUB_TOKEN, which starts no run
	StartsUnknown Starts = "unknown"
	// StartsApproval is a pull request's opening, new commits or reopening
	// raised by GITHUB_TOKEN: GitHub makes the run of a pull_request workflow,
	// and it waits until someone with write access approves it.
	StartsApproval Starts = "approval"
)

// approved are the activities GITHUB_TOKEN raises a pull_request run for,
// held for approval, as
// https://github.com/github/docs/blob/main/data/reusables/actions/actions-do-not-trigger-workflows.md
// says. Any other activity starts nothing, and pull_request_target, which the
// exception does not name, nothing either.
var approved = []string{"pull_request.opened", "pull_request.synchronize", "pull_request.reopened"}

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
	// paths are the conditions on each way through the rule to what it does.
	paths [][]expr.Expr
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
	labelPath    = "github.event.label.name"
	labelsPath   = "github.event.issue.labels.*.name"
	prLabelsPath = "github.event.pull_request.labels.*.name"
	typePath     = "github.event.issue.type.name"
	typedPath    = "github.event.type.name"
)

// argPath is where the event says what it was about, for the events whose
// subject makes a state of its own.
var argPath = map[string]string{
	"issues.labeled": labelPath, "issues.unlabeled": labelPath,
	"pull_request.labeled": labelPath, "pull_request.unlabeled": labelPath,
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
		dispatch(w, jobs)
	}
	for _, n := range g.Nodes {
		for i := range n.Out {
			for _, m := range g.Nodes {
				if len(m.After) == 0 && slices.ContainsFunc(m.In, func(p Port) bool { return meets(n.Out[i].Port, p) }) {
					if _, ok := g.reaches(n.Out[i], m, m.In); !ok {
						n.Out[i].Not = append(n.Out[i].Not, m.Key)
					}
				}
			}
		}
	}
	return g
}

// Completed is the event a run of another workflow raises when it is done.
// A rule that starts one is followed to that run's end, where a rule waiting
// for it with workflow_run starts.
const Completed = "workflow_run.completed"

// dispatch has the rules of a workflow raise the end of each workflow its
// jobs start, and each repository_dispatch they raise by its name. A job that
// does nothing to an issue is no rule, so the rules that wait for it with
// needs raise it in its place; where none does, the rules the workflow starts
// with. GITHUB_TOKEN may start a workflow: GitHub makes an exception of
// workflow_dispatch and repository_dispatch.
func dispatch(w *workflow.Workflow, rules map[string]*Node) {
	byID := map[string]*workflow.Job{}
	for _, j := range w.Jobs {
		byID[j.ID] = j
	}
	for _, j := range w.Jobs {
		for _, d := range j.Dispatches() {
			p := Port{Event: Completed, Arg: d.Workflow}
			if d.Event != "" {
				p = Port{Event: catalog.Free, Arg: d.Event}
			}
			for _, n := range carriers(w, j, byID, rules) {
				p.Kinds = slices.Clone(n.Kinds)
				n.Out = addRun(n.Out, p)
			}
		}
	}
}

// carriers are the rules that stand for a job in the lifecycle: the job
// itself, or the nearest rules that wait for it, or else the workflow's first
// rules.
func carriers(w *workflow.Workflow, j *workflow.Job, byID map[string]*workflow.Job, rules map[string]*Node) []*Node {
	if n := rules[j.ID]; n != nil {
		return []*Node{n}
	}
	var out []*Node
	// waits says whether a job waits for j through jobs that are no rules.
	var waits func(x *workflow.Job, seen map[string]bool) bool
	waits = func(x *workflow.Job, seen map[string]bool) bool {
		for _, need := range x.Needs {
			if need == j.ID {
				return true
			}
			if up := byID[need]; up != nil && rules[need] == nil && !seen[need] {
				seen[need] = true
				if waits(up, seen) {
					return true
				}
			}
		}
		return false
	}
	for _, x := range w.Jobs {
		if n := rules[x.ID]; n != nil && waits(x, map[string]bool{}) {
			out = append(out, n)
		}
	}
	if len(out) > 0 {
		return out
	}
	for _, x := range w.Jobs {
		if n := rules[x.ID]; n != nil && len(n.After) == 0 {
			out = append(out, n)
		}
	}
	return out
}

func addRun(out []Emit, p Port) []Emit {
	for _, e := range out {
		if e.ID() == p.ID() {
			return out
		}
	}
	return append(out, Emit{Port: p, Starts: StartsYes})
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
			n.paths = append(n.paths, paths[len(paths)-1].conds)
		}
	}
	starts := ports(w, j)
	for _, kind := range append([]string{Any}, g.Kinds...) {
		for _, start := range starts {
			for _, p := range paths {
				env := &env{start: start, kind: kind, kinds: kinds}
				if !holds(p.conds, env) {
					continue
				}
				n.Kinds = with(n.Kinds, kind)
				n.In = addPort(n.In, start, kind)
				for _, l := range required(p.conds, env, labelsPath) {
					n.From = addPort(n.From, labeled(l), kind)
				}
				for _, l := range required(p.conds, env, prLabelsPath) {
					n.From = addPort(n.From, prLabeled(l), kind)
				}
				for _, a := range p.actions {
					for _, e := range a.Op.Effects {
						known := e.Arg != "" && !e.Dynamic()
						switch {
						case !known:
						case (e.Kind == catalog.Unlabel || e.Kind == catalog.Read) && !slices.Contains(kinds.Labels, e.Arg):
							n.From = addPort(n.From, labeled(e.Arg), kind)
						// A pull request's labels tell no kinds of issue apart.
						case e.Kind == catalog.PRUnlabel || e.Kind == catalog.PRRead:
							n.From = addPort(n.From, prLabeled(e.Arg), kind)
						}
						n.Out = addEmit(n.Out, e, p.token, kind, kinds)
					}
				}
			}
		}
	}
	n.In = joinCases(n.In)
	return n
}

// cases are the pairs of cases a rule's condition may tell apart.
var cases = [][2]string{{catalog.OnlyMerged, catalog.OnlyUnmerged}, {catalog.OnlyPR, catalog.OnlyIssue}}

// joinCases puts the two cases of an event back into one port where a rule
// starts on both: its condition does not tell them apart.
func joinCases(in []Port) []Port {
	var out []Port
	for _, p := range in {
		p.Kinds = slices.Clone(p.Kinds)
		for _, c := range cases {
			if p.push || p.Only != c[0] && p.Only != c[1] {
				continue
			}
			other := p
			other.Only = c[0]
			if p.Only == c[0] {
				other.Only = c[1]
			}
			i := slices.IndexFunc(in, func(q Port) bool { return q.ID() == other.ID() && q.Target == p.Target && !q.push })
			if i < 0 {
				continue
			}
			p.Only = ""
			for _, k := range in[i].Kinds {
				p.Kinds = with(p.Kinds, k)
			}
		}
		j := slices.IndexFunc(out, func(q Port) bool { return q.ID() == p.ID() && q.Target == p.Target && q.push == p.push })
		if j < 0 {
			out = append(out, p)
			continue
		}
		for _, k := range p.Kinds {
			out[j].Kinds = with(out[j].Kinds, k)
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

func prLabeled(label string) Port { return Port{Event: "pull_request.labeled", Arg: label} }

// required lists the labels an issue has to carry for the conditions to hold:
// one they cannot hold without, and one of several joined by "or", any of which
// lets them hold. A label that tells kinds of issue apart is no state, so it is
// left out.
//
// path is where the labels are listed: an issue's, or a pull request's, whose
// labels tell no kinds apart.
func required(conds []expr.Expr, e *env, path string) []string {
	var asked []string
	for _, c := range conds {
		for _, l := range c.Asked(path) {
			if path != labelsPath || !slices.Contains(e.kinds.Labels, l) {
				asked = with(asked, l)
			}
		}
	}
	if len(asked) == 0 {
		return nil
	}
	e = &env{start: e.start, kind: e.kind, kinds: e.kinds, path: path}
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
		if t.Merge {
			out = append(out, Port{Event: merged, Only: catalog.OnlyMerged, push: true})
			continue
		}
		if t.Event == "workflow_run" && len(t.Workflows) > 0 {
			for _, typ := range RunTypes(t) {
				for _, name := range t.Workflows {
					out = append(out, Port{Event: "workflow_run." + typ, Arg: name})
				}
			}
			continue
		}
		// A dispatch's type is its sender's name for it, a state of its own.
		if t.Event == catalog.Free && len(t.Types) > 0 {
			for _, name := range t.Types {
				out = append(out, Port{Event: t.Event, Arg: name})
			}
			continue
		}
		types := catalog.TypesOf(t.Event, t.Types)
		// A run of no workflow named is the event alone, as it always was.
		if len(types) == 0 || t.Event == "workflow_run" {
			out = append(out, Port{Event: t.Event})
			continue
		}
		// pull_request_target is the pull request's own activity, so it stands
		// where pull_request does: a merge is one merge.
		name, target := t.Event, t.Event == "pull_request_target"
		if target {
			name = "pull_request"
		}
		for _, typ := range types {
			event := name + "." + typ
			for _, c := range conds(j) {
				for _, arg := range c.Compared(argPath[event]) {
					p := Port{Event: event, Arg: arg, Target: target}
					if !slices.ContainsFunc(out, func(q Port) bool { return q.ID() == p.ID() }) {
						out = append(out, p)
					}
				}
			}
			// Each case is tried on its own, and joined again where the
			// condition does not tell them apart: see joinCases.
			switch {
			case event == merged:
				out = append(out, Port{Event: event, Only: catalog.OnlyMerged, Target: target}, Port{Event: event, Only: catalog.OnlyUnmerged, Target: target})
			case name == "issue_comment":
				out = append(out, Port{Event: event, Only: catalog.OnlyPR}, Port{Event: event, Only: catalog.OnlyIssue})
			default:
				out = append(out, Port{Event: event, Target: target})
			}
		}
	}
	return out
}

// RunTypes are the activities of the runs a workflow_run waits for: all of
// them where it names none.
func RunTypes(t workflow.Trigger) []string {
	if len(t.Types) == 0 {
		return []string{"*"}
	}
	return t.Types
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
	out := Emit{Port: Port{Event: spec.Event, Only: spec.Only}, State: spec.State, Starts: startsBy[token]}
	if out.Starts == StartsNo && slices.Contains(approved, spec.Event) {
		out.Starts = StartsApproval
	}
	if argPath[spec.Event] != "" && !e.Dynamic() {
		out.Arg = e.Arg
	}
	out.Values = written(e)
	return out, true
}

// written are the values an effect writes out, by the path a condition on the
// event it raises reads them at. One known only at run time is left out: a
// variable, @me, or a milestone given by its number.
func written(e catalog.Effect) map[string]string {
	path := ""
	switch e.Kind {
	case catalog.Close:
		if e.Reason != "" {
			return map[string]string{"github.event.issue.state_reason": e.Reason}
		}
	case catalog.Assign, catalog.PRAssign:
		path = "github.event.assignee.login"
	case catalog.Milestone, catalog.PRMilestone:
		if _, err := strconv.Atoi(e.Arg); err == nil {
			return nil
		}
		path = "github.event.milestone.title"
	}
	if path == "" || e.Arg == "" || e.Dynamic() || strings.HasPrefix(e.Arg, "@") {
		return nil
	}
	return map[string]string{path: e.Arg}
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
			// Where two steps write different values, only a run tells which.
			maps.DeleteFunc(out[i].Values, func(k, v string) bool { return emit.Values[k] != v })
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
		if len(n.After) > 0 {
			continue
		}
		if s, ok := g.reaches(e, n, n.In); ok {
			out = append(out, Link{n, s})
		}
	}
	return out
}

// reaches says whether an event starts a rule at any of the ports given, and
// how: whether it meets one of them, and the rule's conditions can hold with
// what the rule raising it writes out. A run held for approval is one of
// pull_request only: where a rule starts on pull_request_target alone, it does
// not start. n is nil where the port is a state a rule waits for an issue in,
// whose conditions are not asked.
func (g *Graph) reaches(e Emit, n *Node, in []Port) (Starts, bool) {
	found, how := false, StartsNo
	for _, p := range in {
		if !meets(e.Port, p) || n != nil && !g.starts(e, n, p) {
			continue
		}
		found = true
		s := e.Starts
		if s == StartsApproval && p.Target {
			s = StartsNo
		}
		if how == StartsNo || s == StartsYes {
			how = s
		}
	}
	return how, found
}

// starts says whether a rule's conditions can hold where an event meets one of
// its starts. They are read again with the event as the rule before raises it:
// with its label, its case, its activity where the start names every one, and
// the values it writes out. A value known only at run time leaves the rule
// starting.
func (g *Graph) starts(e Emit, n *Node, p Port) bool {
	if len(n.paths) == 0 {
		return true
	}
	start := p
	if strings.HasSuffix(p.Event, ".*") {
		start.Event = e.Event
	}
	start.Arg = e.Arg
	if e.Only != "" {
		start.Only = e.Only
	}
	kinds := p.Kinds
	if len(e.Kinds) > 0 && len(p.Kinds) > 0 {
		kinds = slices.DeleteFunc(slices.Clone(p.Kinds), func(k string) bool { return !slices.Contains(e.Kinds, k) })
	}
	if len(kinds) == 0 {
		kinds = []string{Any}
	}
	for _, kind := range kinds {
		for _, conds := range n.paths {
			if holds(conds, &env{start: start, kind: kind, kinds: g.kinds, raised: &e}) {
				return true
			}
		}
	}
	return false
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

// Before lists the workflows that lead to a port. Where the port is where the
// rule to starts, an event has to meet its conditions too; to is nil for a
// state a rule waits for an issue in.
func (g *Graph) Before(p Port, to *Node) []Link {
	var out []Link
	for _, n := range g.Nodes {
		for _, e := range n.Out {
			if s, ok := g.reaches(e, to, []Port{p}); ok {
				out = append(out, Link{n, s})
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
	if !event || to.Arg != "" && from.Arg != to.Arg || from.Only != "" && to.Only != "" && from.Only != to.Only {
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
	// have are the labels the issue is supposed to carry, or not to, as listed
	// at path: the issue's, or the pull request's.
	have map[string]bool
	path string
	// raised is the event as a rule before raises it, with what that rule
	// writes out; nil where anyone may raise it.
	raised *Emit
}

func (e *env) Lookup(path string) expr.Value {
	event, action, _ := strings.Cut(e.start.Event, ".")
	if e.start.push {
		event, action = "push", ""
	}
	if e.start.Target {
		event = "pull_request_target"
	}
	if event == catalog.Free {
		action = e.start.Arg
	}
	if e.raised != nil {
		if v, ok := e.raised.Values[path]; ok {
			return expr.Str(v)
		}
	}
	switch path {
	case "github.event_name":
		return expr.Str(event)
	case "github.event.action":
		if action != "" && action != "*" {
			return expr.Str(action)
		}
	case "github.event.issue.pull_request":
		switch {
		case event == "issues" || e.start.Only == catalog.OnlyIssue:
			return expr.Null
		case e.start.Only == catalog.OnlyPR:
			return expr.Value{Known: true, V: []any{}}
		}
	case "github.event.pull_request.merged":
		switch {
		case e.start.push:
		case e.start.Only == catalog.OnlyMerged:
			return expr.Value{Known: true, V: true}
		case e.start.Only == catalog.OnlyUnmerged:
			return expr.Value{Known: true, V: false}
		}
	case typePath:
		if t, ok := strings.CutPrefix(e.kind, "type:"); ok {
			return expr.Str(t)
		}
	case "github.event.issue.state":
		if s, ok := states[action]; ok && event == "issues" {
			return expr.Str(s)
		}
	case "github.event.pull_request.state":
		if s, ok := states[action]; ok && (event == "pull_request" || event == "pull_request_target") {
			return expr.Str(s)
		}
	}
	if path == argPath[e.start.Event] && path != "" {
		if e.start.Arg != "" {
			return expr.Str(e.start.Arg)
		}
		if e.raised != nil {
			return expr.Value{} // a label known only at run time
		}
		return expr.Value{Known: true, Other: true}
	}
	if !carries(event, action, path) {
		return expr.Null
	}
	return expr.Value{}
}

func (e *env) Has(path, item string) expr.Tri {
	if path != labelsPath && path != prLabelsPath {
		return expr.Unknown
	}
	if has, ok := e.have[strings.ToLower(item)]; ok && path == e.path {
		if has {
			return expr.True
		}
		return expr.False
	}
	labeled := map[string]string{labelsPath: "issues.labeled", prLabelsPath: "pull_request.labeled"}[path]
	if e.start.Event == labeled && strings.EqualFold(e.start.Arg, item) {
		return expr.True
	}
	if path == prLabelsPath {
		return expr.Unknown
	}
	if label, ok := strings.CutPrefix(e.kind, "label:"); ok && slices.Contains(e.kinds.Labels, item) {
		if strings.EqualFold(label, item) {
			return expr.True
		}
		return expr.False
	}
	return expr.Unknown
}
