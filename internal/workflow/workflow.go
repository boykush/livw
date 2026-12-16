// Package workflow reads GitHub Actions workflow files, and the annotations in
// them that say what each script does to GitHub.
package workflow

import (
	"fmt"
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

// Workflow is one file: one rule of the team.
type Workflow struct {
	Key      string // file name without its extension
	File     string // slash path from the repository's root
	Name     string
	Purpose  string // the comment above name:
	Triggers []Trigger
	Jobs     []*Job
}

// Trigger is one event under on:.
type Trigger struct {
	Event string
	Types []string // empty when the workflow names none
	Crons []string
	Line  int
}

// Job is one job. Conds gathers its own condition and those of the jobs it waits
// for, since a job skipped takes with it the ones that need it.
type Job struct {
	ID, Name, If string
	Needs        []string
	Conds        []expr.Expr
	Steps        []*Step
	Line         int
	cond         expr.Expr
}

// Step is one step. Only what the site draws is kept.
type Step struct {
	Name, If string
	Cond     expr.Expr
	Actions  []Action
	Token    Token
	Line     int
}

// Action is one annotated operation.
type Action struct {
	Op      catalog.Operation
	Raw     string
	Purpose string
	Line    int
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

// Load reads every workflow under root.
func Load(root string) ([]*Workflow, []Problem, error) {
	entries, err := os.ReadDir(filepath.Join(root, Dir))
	if err != nil {
		return nil, nil, err
	}
	var flows []*Workflow
	var problems []Problem
	for _, e := range entries {
		ext := filepath.Ext(e.Name())
		if e.IsDir() || ext != ".yml" && ext != ".yaml" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, Dir, e.Name()))
		if err != nil {
			return nil, nil, err
		}
		w, found := Parse(filepath.ToSlash(filepath.Join(Dir, e.Name())), data)
		problems = append(problems, found...)
		if w != nil {
			flows = append(flows, w)
		}
	}
	return flows, problems, nil
}

// AboutIssues says whether the workflow starts on an issue or changes one.
func (w *Workflow) AboutIssues() bool {
	for _, t := range w.Triggers {
		if _, ok := catalog.IssueEvents[t.Event]; ok {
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
	file     string
	problems []Problem
}

func (r *reader) report(line int, fatal bool, format string, args ...any) {
	r.problems = append(r.problems, Problem{r.file, line, fmt.Sprintf(format, args...), fatal})
}

// Parse reads one workflow file.
func Parse(file string, data []byte) (*Workflow, []Problem) {
	r := &reader{file: file}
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
		w.Triggers = r.triggers(on)
	}
	env := tokenEnv(get(root, "env"))
	if jobs := get(root, "jobs"); jobs != nil {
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
		known, ok := catalog.IssueEvents[t.Event]
		for _, typ := range t.Types {
			if ok && !slices.Contains(known, typ) {
				r.report(t.Line, true, "%s has no activity type %q", t.Event, typ)
			}
		}
	}
	return out
}

func (r *reader) job(id, n *yaml.Node, env Token) *Job {
	j := &Job{ID: id.Value, Name: id.Value, Line: id.Line}
	if v := get(n, "name"); v != nil {
		j.Name = v.Value
	}
	j.Needs = strs(get(n, "needs"))
	j.If, j.cond = r.cond(get(n, "if"))
	if t := tokenEnv(get(n, "env")); t != TokenUnknown {
		env = t
	}
	if steps := get(n, "steps"); steps != nil {
		for _, s := range steps.Content {
			j.Steps = append(j.Steps, r.step(s, env))
		}
	}
	return j
}

func (r *reader) step(n *yaml.Node, env Token) *Step {
	s := &Step{Line: n.Line, Token: env}
	if v := get(n, "name"); v != nil {
		s.Name = v.Value
	}
	s.If, s.Cond = r.cond(get(n, "if"))
	if t := tokenEnv(get(n, "env")); t != TokenUnknown {
		s.Token = t
	}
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
	script := get(n, "run")
	if strings.HasPrefix(uses, "actions/github-script@") {
		script = get(with, "script")
		if s.Token == TokenUnknown {
			s.Token = TokenActions // the action's own default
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
			s.Actions = append(s.Actions, r.annotations(lines, c.Line-len(lines))...)
		}
	}
	if script != nil {
		first := script.Line
		if script.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
			first++
		}
		s.Actions = append(s.Actions, r.annotations(strings.Split(script.Value, "\n"), first)...)
		r.drift(s, script.Value, first)
	}
	return s
}

var (
	marker  = regexp.MustCompile(`^\s*(?:#|//)\s*livw:\s*(.*?)\s*$`)
	comment = regexp.MustCompile(`^\s*(?:#|//)\s?(.*?)\s*$`)
)

// annotations finds each marked comment and the comment lines right below it,
// which say what the operation is for. first is the line number of lines[0].
func (r *reader) annotations(lines []string, first int) []Action {
	var out []Action
	for i := 0; i < len(lines); i++ {
		m := marker.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		a := Action{Raw: m[1], Line: first + i}
		for i+1 < len(lines) && marker.FindString(lines[i+1]) == "" {
			c := comment.FindStringSubmatch(lines[i+1])
			if c == nil {
				break
			}
			a.Purpose = join(a.Purpose, c[1])
			i++
		}
		op, err := catalog.Parse(a.Raw)
		if err != nil {
			r.report(a.Line, true, "%v", err)
			continue
		}
		a.Op = op
		out = append(out, a)
	}
	return out
}

var ghIssue = regexp.MustCompile(`\bgh\s+issue\s+([a-z]+)`)

// drift compares the gh issue commands a script runs with the ones its
// annotations name. Whether a purpose still tells the truth is for a reader.
func (r *reader) drift(s *Step, script string, first int) {
	ran, said := map[string]int{}, map[string]int{}
	for i, line := range strings.Split(script, "\n") {
		if comment.MatchString(line) {
			continue
		}
		for _, m := range ghIssue.FindAllStringSubmatch(line, -1) {
			name := "gh issue " + m[1]
			if op, err := catalog.Parse(name); err == nil && op.Effects[0].Kind == catalog.Read {
				continue
			}
			if _, ok := ran[name]; !ok {
				ran[name] = first + i
			}
		}
	}
	for _, a := range s.Actions {
		if a.Op.Surface == catalog.CLI && a.Op.Effects[0].Kind != catalog.Read {
			said[a.Op.Name] = a.Line
		}
	}
	for name, line := range ran {
		if _, ok := said[name]; !ok {
			r.report(line, false, "the script runs `%s`, and no livw: comment says so", name)
		}
	}
	for name, line := range said {
		if _, ok := ran[name]; !ok {
			r.report(line, false, "the comment names `%s`, which the script does not run", name)
		}
	}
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

func tokenEnv(env *yaml.Node) Token {
	for _, k := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if v := get(env, k); v != nil {
			return tokenOf(v.Value)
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

// purposeAbove reads the comment at the top of the file, above its first key.
func purposeAbove(doc, root *yaml.Node) string {
	text := ""
	for _, c := range []string{doc.HeadComment, root.HeadComment, root.Content[0].HeadComment} {
		for line := range strings.SplitSeq(c, "\n") {
			m := comment.FindStringSubmatch(line)
			if m != nil && !strings.HasPrefix(m[1], "yaml-language-server") {
				text = join(text, m[1])
			}
		}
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
