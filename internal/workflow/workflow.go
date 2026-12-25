// Package workflow reads GitHub Actions workflow files, and the annotations in
// them that say what each script does to GitHub.
package workflow

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/boykush/livw/internal/catalog"
	"github.com/boykush/livw/internal/expr"
	"gopkg.in/yaml.v3"
)

// Dir is where GitHub looks for workflows, from the repository's root.
var Dir = filepath.Join(".github", "workflows")

// Workflow is one file: the rules of the team that share a context, one for
// each job.
type Workflow struct {
	Key      string // file name without its extension
	File     string // slash path from the repository's root
	Name     string
	Purpose  string // the comment above the file's first key
	Triggers []Trigger
	Jobs     []*Job
}

// Trigger is one event under on:.
type Trigger struct {
	Event string
	Types []string // empty when the workflow names none
	Crons []string
	// Branches are those a push names, and Tags says it names tags as well.
	Branches []string
	Tags     bool
	// Workflows are the workflows a workflow_run waits for, by name.
	Workflows []string
	// Merge marks a push to the default branch alone, read as the merge of a
	// pull request: see ReadMerges.
	Merge bool
	Line  int
}

// ReadMerges marks every push that names the default branch alone, and no tags,
// as the merge of a pull request into it. A rule that has to act where the ref
// is the default branch starts on that push instead of the pull request's
// closing, and it stands for the same step of an issue's life.
func ReadMerges(flows []*Workflow, branch string) {
	for _, w := range flows {
		for i, t := range w.Triggers {
			w.Triggers[i].Merge = t.Event == "push" && !t.Tags && len(t.Branches) > 0 &&
				!slices.ContainsFunc(t.Branches, func(b string) bool { return b != branch })
		}
	}
}

// Job is one job. Conds gathers its own condition and those of the jobs it waits
// for, since a job skipped takes with it the ones that need it.
type Job struct {
	// Name is the rule's, and Purpose what it is for: the comment above the job.
	ID, Name, If, Purpose string
	Needs                 []string
	Conds                 []expr.Expr
	Steps                 []*Step
	Line                  int
	// Agent marks the job of an agentic workflow that its agent runs in.
	Agent bool
	cond  expr.Expr
}

// Step is one step. Only what the site draws is kept.
type Step struct {
	Name, If string
	Cond     expr.Expr
	Actions  []Action
	Token    Token
	// Dispatches are the workflows the step starts, with gh workflow run or
	// the API, and the repository_dispatch events it raises.
	Dispatches []Dispatch
	Line       int
}

// Dispatch is one workflow a step starts, raising its workflow_dispatch.
// Workflow is its name, as a workflow_run names it: Load finds the name of
// one written as its file. As Parse reads it, it is as the call writes it.
// A repository_dispatch starts no workflow by name: Event is its event_type,
// and Workflow is empty.
type Dispatch struct {
	Workflow string
	Event    string
	Line     int
}

// Dispatches lists the workflows the job starts.
func (j *Job) Dispatches() []Dispatch {
	var out []Dispatch
	for _, s := range j.Steps {
		out = append(out, s.Dispatches...)
	}
	return out
}

// Action is one thing a step does on GitHub.
type Action struct {
	Op catalog.Operation
	// Raw is the call, as the script makes it or as a comment names it.
	Raw     string
	Purpose string
	Line    int
	// File is the action file the call is written in, where that is not the
	// workflow's own.
	File string
	// Unread marks a call about issues that livw could not put into words, and
	// that no comment names. It is drawn as just that, never guessed at.
	Unread bool
	// May marks what an agent is allowed to do, not bound to: a safe output.
	May bool
}

// Writes says whether the action changes anything.
func (a Action) Writes() bool {
	return a.Unread || !catalog.Reads(a.Op.Effects[0].Kind)
}

// Token is whose authority a step acts with. It decides whether what the step
// does can start another workflow: GitHub raises no run for GITHUB_TOKEN.
type Token string

const (
	TokenUnknown Token = "unknown"
	TokenActions Token = "github-token"
	TokenOther   Token = "other"
)

// Problem is something to fix in a workflow file. Fatal ones stop a build.
type Problem struct {
	File    string
	Line    int
	Message string
	Fatal   bool
}

func (p Problem) String() string { return fmt.Sprintf("%s:%d: %s", p.File, p.Line, p.Message) }

// Load reads the workflows under root that are enabled for livw. Of the others
// only YAML that cannot be read is reported, and it stops no build.
func Load(root string) ([]*Workflow, []Problem, error) {
	entries, err := os.ReadDir(filepath.Join(root, Dir))
	if err != nil {
		return nil, nil, err
	}
	var flows []*Workflow
	var problems []Problem
	// names gives the name of every workflow by its file, enabled or not: a
	// workflow livw does not read is still one another can start.
	names := map[string]string{}
	for _, e := range entries {
		ext := filepath.Ext(e.Name())
		if e.IsDir() || ext != ".yml" && ext != ".yaml" && ext != agenticExt {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, Dir, e.Name()))
		if err != nil {
			return nil, nil, err
		}
		file := filepath.ToSlash(filepath.Join(Dir, e.Name()))
		if ext == agenticExt {
			// Other Markdown may sit there too, and is none of livw's.
			fm, ok := frontmatter(data)
			if !ok {
				continue
			}
			if on, _ := Head(file, fm); !on {
				continue
			}
		} else if compiled(entries, e.Name()) {
			names[e.Name()] = nameOf(file, data)
			continue
		}
		enabled, marks := Head(file, data)
		problems = append(problems, marks...)
		if ext != agenticExt {
			names[e.Name()] = nameOf(file, data)
		}
		if !enabled {
			if err := yaml.Unmarshal(data, &yaml.Node{}); err != nil {
				problems = append(problems, Problem{file, 1, err.Error(), false})
			}
			continue
		}
		w, found := parse(root, file, data)
		// An action used twice is read twice, and says the same both times.
		for _, p := range found {
			if !slices.Contains(problems, p) {
				problems = append(problems, p)
			}
		}
		if w != nil {
			flows = append(flows, w)
		}
	}
	for _, w := range flows {
		for _, j := range w.Jobs {
			for _, s := range j.Steps {
				for i, d := range s.Dispatches {
					if name, ok := names[d.Workflow]; ok {
						s.Dispatches[i].Workflow = name
					}
				}
			}
		}
	}
	return flows, problems, nil
}

// nameOf is the name GitHub gives a workflow: its name:, or its path where it
// has none.
func nameOf(file string, data []byte) string {
	var top struct {
		Name string `yaml:"name"`
	}
	if yaml.Unmarshal(data, &top) == nil && top.Name != "" {
		return top.Name
	}
	return file
}

// The marker is a comment above name: that says whether livw reads the file.
// It is a comment, as GitHub refuses a key it does not know, and it is its place
// at the head of the file that tells it from the livw: notes on calls.
const (
	Enabled  = "# livw: enabled"
	Disabled = "# livw: disabled"
)

// head is a line at the margin that speaks to livw.
var head = regexp.MustCompile(`^#\s*livw\b`)

// Head says whether a workflow file is enabled for livw by the lines above its
// name: key, or above its first key when it has none. A file says so at most
// once, with Enabled or Disabled; any other livw line there is a problem.
func Head(file string, data []byte) (bool, []Problem) {
	type mark struct {
		line int
		text string
	}
	var marks []mark
	first, name := -1, -1
	for i, line := range strings.Split(string(data), "\n") {
		line = strings.TrimRight(line, " \t\r")
		switch {
		case head.MatchString(line):
			marks = append(marks, mark{i, line})
		case line == "" || line == "---" || strings.ContainsAny(line[:1], "# \t-"):
		case topName.MatchString(line):
			name = i
		case first < 0:
			first = i
		}
		if name >= 0 {
			break
		}
	}
	end := name
	if end < 0 {
		end = first
	}
	var problems []Problem
	enabled, said := false, 0
	for _, m := range marks {
		if end < 0 || m.line > end {
			break
		}
		switch m.text {
		case Enabled, Disabled:
			said++
			enabled = m.text == Enabled
			if said > 1 {
				problems = append(problems, Problem{file, m.line + 1, "the head of the file says more than once whether livw reads it", false})
			}
		default:
			problems = append(problems, Problem{file, m.line + 1, fmt.Sprintf("%q is not a marker: write %q or %q above name:", m.text, Enabled, Disabled), false})
		}
	}
	return enabled && said == 1, problems
}

var topName = regexp.MustCompile(`^(name|"name"|'name')\s*:`)

// AboutIssues says whether the workflow starts on an issue or changes one, or
// the pull request that carries its work.
func (w *Workflow) AboutIssues() bool {
	for _, t := range w.Triggers {
		if catalog.About[t.Event] || t.Merge {
			return true
		}
	}
	for _, j := range w.Jobs {
		for _, s := range j.Steps {
			if len(s.Actions) > 0 {
				return true
			}
		}
	}
	return false
}

type reader struct {
	// root is the repository's, where the actions a step uses are looked up.
	// Empty when there is only the file.
	root string
	file string
	// within are the action files being read, this one's callers included.
	within   []string
	problems []Problem
}

func (r *reader) report(line int, fatal bool, format string, args ...any) {
	r.problems = append(r.problems, Problem{r.file, line, fmt.Sprintf(format, args...), fatal})
}

// Parse reads one workflow file, without the actions it uses. An agentic
// workflow's is read from its frontmatter.
func Parse(file string, data []byte) (*Workflow, []Problem) {
	return parse("", file, data)
}

func parse(repo, file string, data []byte) (*Workflow, []Problem) {
	r := &reader{root: repo, file: file}
	agentic := filepath.Ext(file) == agenticExt
	if agentic {
		var ok bool
		if data, ok = frontmatter(data); !ok {
			r.report(1, true, "no frontmatter between --- lines")
			return nil, r.problems
		}
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		r.report(1, true, "%v", err)
		return nil, r.problems
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		r.report(1, true, "not a workflow")
		return nil, r.problems
	}
	root := doc.Content[0]
	base := filepath.Base(file)
	w := &Workflow{File: file, Key: strings.TrimSuffix(base, filepath.Ext(base))}
	w.Name = w.Key
	if n := get(root, "name"); n != nil {
		w.Name = n.Value
	}
	w.Purpose = purposeAbove(&doc, root)
	if on := get(root, "on"); on != nil {
		if agentic {
			on = events(on)
		}
		w.Triggers = r.triggers(on)
	}
	env := scope{}.with(get(root, "env"))
	if agentic {
		r.agentic(w, root, env)
	} else if jobs := get(root, "jobs"); jobs != nil {
		for id, n := range pairs(jobs) {
			w.Jobs = append(w.Jobs, r.job(id, n, env))
		}
	}
	inheritConds(w.Jobs)
	return w, r.problems
}

func (r *reader) triggers(on *yaml.Node) []Trigger {
	var out []Trigger
	switch on.Kind {
	case yaml.ScalarNode:
		out = append(out, Trigger{Event: on.Value, Line: on.Line})
	case yaml.SequenceNode:
		for _, n := range on.Content {
			out = append(out, Trigger{Event: n.Value, Line: n.Line})
		}
	case yaml.MappingNode:
		for event, n := range pairs(on) {
			t := Trigger{Event: event.Value, Line: event.Line, Types: strs(get(n, "types"))}
			if event.Value == "push" {
				t.Branches = strs(get(n, "branches"))
				t.Tags = get(n, "tags") != nil || get(n, "tags-ignore") != nil
			}
			if event.Value == "workflow_run" {
				t.Workflows = strs(get(n, "workflows"))
			}
			if event.Value == "schedule" {
				for _, c := range n.Content {
					if cron := get(c, "cron"); cron != nil {
						t.Crons = append(t.Crons, cron.Value)
					}
				}
			}
			out = append(out, t)
		}
	}
	for _, t := range out {
		known, ok := catalog.Events[t.Event]
		if !ok || t.Event == catalog.Free {
			continue
		}
		if len(known) == 0 && len(t.Types) > 0 {
			r.report(t.Line, true, "%s has no activity types", t.Event)
			continue
		}
		for _, typ := range t.Types {
			if !slices.Contains(known, typ) {
				r.report(t.Line, true, "%s has no activity type %q", t.Event, typ)
			}
		}
	}
	return out
}

func (r *reader) job(id, n *yaml.Node, env scope) *Job {
	j := &Job{ID: id.Value, Name: id.Value, Line: id.Line, Purpose: paragraph(id.HeadComment)}
	if v := get(n, "name"); v != nil {
		j.Name = v.Value
	}
	j.Needs = strs(get(n, "needs"))
	j.If, j.cond = r.cond(get(n, "if"))
	env = env.with(get(n, "env"))
	if steps := get(n, "steps"); steps != nil {
		for _, s := range steps.Content {
			j.Steps = append(j.Steps, r.steps(s, env)...)
		}
	}
	return j
}

func (r *reader) step(n *yaml.Node, env scope) *Step {
	env = env.with(get(n, "env"))
	s := &Step{Line: n.Line, Token: env.token()}
	if v := get(n, "name"); v != nil {
		s.Name = v.Value
	}
	s.If, s.Cond = r.cond(get(n, "if"))
	uses, with := "", get(n, "with")
	if v := get(n, "uses"); v != nil {
		uses = v.Value
		// An action reads its token from its inputs, not from the environment.
		s.Token = TokenUnknown
		for _, k := range []string{"github-token", "token", "repo-token"} {
			if v := get(with, k); v != nil {
				s.Token = tokenOf(v.Value)
			}
		}
	}

	// An action with no script of its own is annotated in the YAML above it.
	comments := []*yaml.Node{n}
	for i := 0; i < len(n.Content) && n.Kind == yaml.MappingNode; i += 2 {
		comments = append(comments, n.Content[i])
	}
	for _, c := range comments {
		if c.HeadComment != "" {
			lines := strings.Split(c.HeadComment, "\n")
			for _, note := range notesIn(lines, c.Line-len(lines)) {
				s.Actions = append(s.Actions, r.named(note)...)
			}
		}
	}

	if strings.HasPrefix(uses, "actions/github-script@") {
		if s.Token == TokenUnknown {
			s.Token = TokenActions // the action's own default
		}
		if script := get(with, "script"); script != nil {
			s.Actions = append(s.Actions, r.javascript(script.Value, firstLine(script))...)
		}
	}
	if run := get(n, "run"); run != nil {
		shell := get(n, "shell")
		if shell == nil || strings.HasPrefix(shell.Value, "bash") || strings.HasPrefix(shell.Value, "sh") {
			var actions []Action
			actions, s.Dispatches = r.shell(run.Value, firstLine(run), env)
			s.Actions = append(s.Actions, actions...)
		} else {
			for _, note := range notesIn(strings.Split(run.Value, "\n"), firstLine(run)) {
				s.Actions = append(s.Actions, r.named(note)...)
			}
		}
	}
	s.Actions = r.statuses(s.Actions, env)
	for _, a := range s.Actions {
		switch {
		case a.Unread:
		case a.Writes() && a.Purpose == "":
			r.report(a.Line, false, "no comment says what `%s` is for", a.Raw)
		}
		for _, e := range a.Op.Effects {
			if e.Dynamic() && catalog.SpecOf(e.Kind).State {
				r.report(a.Line, false, "%s is only known when the workflow runs: name the operation with livw[…]", e.Arg)
			}
		}
	}
	return s
}

// statuses holds the Status an annotation names to the step's env.STATUS,
// which the script sets it to, so the two cannot drift apart. One the env
// knows and the annotation leaves out is filled in, and reported.
func (r *reader) statuses(actions []Action, env scope) []Action {
	want, set := env["STATUS"]
	if !set || strings.Contains(want, "$") {
		return actions
	}
	for i, a := range actions {
		got := a.Op.Arg(catalog.Option)
		switch {
		case a.Op.Name != setField || a.Op.Field != "" && a.Op.Field != catalog.StatusField:
		case got == "":
			r.report(a.Line, false, "the step sets STATUS: %s, so write it in the annotation: livw[%s field=%s option=%s]", want, a.Raw, catalog.StatusField, quote(want))
			actions[i].Op.Field = catalog.StatusField
			actions[i].Op.Effects = append(slices.Clone(a.Op.Effects), catalog.Effect{Kind: catalog.Option, Arg: want})
		case got != want:
			r.report(a.Line, false, "option=%s differs from the step's STATUS: %s", got, want)
		}
	}
	return actions
}

// setField is the mutation that sets a Project's single-select field.
const setField = "updateProjectV2ItemFieldValue"

func quote(v string) string {
	if strings.ContainsAny(v, " \t") {
		return `"` + v + `"`
	}
	return v
}

func firstLine(script *yaml.Node) int {
	if script.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
		return script.Line + 1
	}
	return script.Line
}

func (r *reader) cond(n *yaml.Node) (string, expr.Expr) {
	if n == nil {
		return "", expr.Expr{}
	}
	e, err := expr.Parse(n.Value)
	if err != nil {
		r.report(n.Line, true, "if: %v", err)
	}
	return strings.TrimSpace(n.Value), e
}

func inheritConds(jobs []*Job) {
	byID := map[string]*Job{}
	for _, j := range jobs {
		byID[j.ID] = j
	}
	for _, j := range jobs {
		seen := map[string]bool{}
		var add func(*Job)
		add = func(x *Job) {
			if seen[x.ID] {
				return
			}
			seen[x.ID] = true
			j.Conds = append(j.Conds, x.cond)
			if x.cond.Calls("always") || x.cond.Calls("cancelled") || x.cond.Calls("failure") {
				return
			}
			for _, need := range x.Needs {
				if up := byID[need]; up != nil {
					add(up)
				}
			}
		}
		add(j)
	}
}

// scope is the environment a script sees, as far as the file says.
type scope map[string]string

func (s scope) with(env *yaml.Node) scope {
	out := maps.Clone(s)
	if out == nil {
		out = scope{}
	}
	for k, v := range pairs(env) {
		out[k.Value] = v.Value
	}
	return out
}

func (s scope) token() Token {
	for _, k := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if v, ok := s[k]; ok {
			return tokenOf(v)
		}
	}
	return TokenUnknown
}

var actionsToken = regexp.MustCompile(`(?i)secrets\.GITHUB_TOKEN|github\.token`)

func tokenOf(v string) Token {
	switch {
	case !actionsToken.MatchString(v):
		return TokenOther
	case strings.Contains(v, "||"):
		return TokenUnknown // a fallback: which one it was shows only in a run
	}
	return TokenActions
}

// generated is what a tool writes above a file it owns.
var generated = regexp.MustCompile(`(?i)\bdo not edit\b`)

// purposeAbove reads the first paragraph of the comment above the file's first
// key. What follows is background, and a generated file's header speaks of the
// tool that wrote it, not of what the workflow is for.
func purposeAbove(doc, root *yaml.Node) string {
	text := ""
	for _, c := range []string{doc.HeadComment, root.HeadComment, root.Content[0].HeadComment} {
		if generated.MatchString(c) {
			return ""
		}
		if text == "" {
			text = paragraph(c)
		}
	}
	return text
}

// paragraph reads the first paragraph of a comment.
func paragraph(c string) string {
	text := ""
	for line := range strings.SplitSeq(c, "\n") {
		m := comment.FindStringSubmatch(line)
		if m != nil && strings.HasPrefix(m[1], "yaml-language-server") || head.MatchString(strings.TrimSpace(line)) {
			continue
		}
		if m == nil || m[1] == "" {
			if text != "" {
				break
			}
			continue
		}
		text = join(text, m[1])
	}
	return text
}

// join puts wrapped lines back together. Japanese takes no space at a wrap.
func join(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	last, _ := utf8.DecodeLastRuneInString(a)
	next, _ := utf8.DecodeRuneInString(b)
	if last > 0x2E80 || next > 0x2E80 {
		return a + b
	}
	return a + " " + b
}

func get(n *yaml.Node, key string) *yaml.Node {
	for k, v := range pairs(n) {
		if k.Value == key {
			return v
		}
	}
	return nil
}

func pairs(n *yaml.Node) func(func(k, v *yaml.Node) bool) {
	return func(yield func(k, v *yaml.Node) bool) {
		if n == nil || n.Kind != yaml.MappingNode {
			return
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			if !yield(n.Content[i], n.Content[i+1]) {
				return
			}
		}
	}
}

func strs(n *yaml.Node) []string {
	if n == nil {
		return nil
	}
	if n.Kind == yaml.ScalarNode {
		return []string{n.Value}
	}
	var out []string
	for _, c := range n.Content {
		out = append(out, c.Value)
	}
	return out
}
