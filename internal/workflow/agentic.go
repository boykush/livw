package workflow

import (
	"bytes"
	"path/filepath"
	"slices"
	"strings"

	"github.com/boykush/livw/internal/catalog"
	"github.com/boykush/livw/internal/expr"
	"gopkg.in/yaml.v3"
)

// An agentic workflow (https://github.github.com/gh-aw/) is written as Markdown:
// its settings in a frontmatter, the agent's instructions below it. livw reads
// the frontmatter a person writes, not the .lock.yml gh-aw compiles from it.
const agenticExt = ".md"

// AgentJob is the id of the one rule an agentic workflow makes.
const AgentJob = "agent"

// frontmatter cuts a Markdown file down to its frontmatter, the opening ---
// kept so that YAML lines are the file's. ok is false when there is none.
func frontmatter(data []byte) ([]byte, bool) {
	lines := bytes.SplitAfter(data, []byte("\n"))
	if len(lines) == 0 || strings.TrimRight(string(lines[0]), " \t\r\n") != "---" {
		return nil, false
	}
	n := len(lines[0])
	for _, l := range lines[1:] {
		if strings.TrimRight(string(l), " \t\r\n") == "---" {
			return data[:n], true
		}
		n += len(l)
	}
	return nil, false
}

// compiled says whether a file is the .lock.yml gh-aw compiles from a source
// beside it, which says the same in words nobody wrote.
func compiled(names map[string]bool, name string) bool {
	base, ok := strings.CutSuffix(name, ".lock.yml")
	return ok && names[base+agenticExt]
}

// agentic reads the frontmatter of an agentic workflow. Its on: and if: are
// those of a workflow; what it does are the safe outputs it allows the agent.
func (r *reader) agentic(root *yaml.Node, doc *yaml.Node) *Workflow {
	base := filepath.Base(r.file)
	w := &Workflow{File: r.file, Key: strings.TrimSuffix(base, filepath.Ext(base))}
	w.Name = w.Key
	if n := get(root, "name"); n != nil {
		w.Name = n.Value
	}
	w.Purpose = purposeAbove(doc, root)
	j := &Job{ID: AgentJob, Name: w.Name, Purpose: w.Purpose, Line: root.Line}
	if n := get(root, "description"); n != nil {
		j.Name = strings.TrimSpace(n.Value)
	}
	var names string
	if on := get(root, "on"); on != nil {
		w.Triggers = r.triggers(on)
		names = labelNames(on)
	}
	j.If, j.cond = r.cond(get(root, "if"))
	// The job's own condition is one expression, as a job's if: is.
	if names != "" {
		test := names
		if j.If != "" {
			test = "(" + names + ") && (" + j.If + ")"
		}
		_, j.cond = r.cond(&yaml.Node{Value: test, Line: root.Line})
	}
	j.Conds = []expr.Expr{j.cond}
	if outs := get(root, "safe-outputs"); outs != nil {
		j.Line = outs.Line
		j.Steps = r.safeOutputs(outs)
	}
	w.Jobs = []*Job{j}
	return w
}

// labelNames reads the names: gh-aw adds to a labeled trigger, the labels it
// starts on, as the condition the compiled workflow tests.
func labelNames(on *yaml.Node) string {
	var tests []string
	for event, n := range pairs(on) {
		if event.Value != "issues" && event.Value != "pull_request" {
			continue
		}
		for _, name := range strs(get(n, "names")) {
			tests = append(tests, "github.event.label.name == '"+strings.ReplaceAll(name, "'", "''")+"'")
		}
	}
	return strings.Join(tests, " || ")
}

// safeOutputs are the steps an agentic workflow takes: what the agent may do,
// one step for each token gh-aw does it with.
func (r *reader) safeOutputs(outs *yaml.Node) []*Step {
	global := agenticToken(get(outs, "github-token"), get(outs, "github-app"), TokenUnknown)
	var steps []*Step
	for name, n := range pairs(outs) {
		settings := map[string][]string{}
		for k, v := range pairs(n) {
			settings[k.Value] = strs(v)
		}
		op, ok := catalog.SafeOutput(name.Value, settings)
		if !ok {
			continue
		}
		a := Action{Op: op, Raw: "safe-outputs." + name.Value, Line: name.Line, May: true, Purpose: paragraph(name.HeadComment)}
		if a.Purpose == "" {
			r.report(a.Line, false, "no comment says what `%s` is for", a.Raw)
		}
		token := agenticToken(get(n, "github-token"), get(n, "github-app"), global)
		i := slices.IndexFunc(steps, func(s *Step) bool { return s.Token == token })
		if i < 0 {
			steps = append(steps, &Step{Line: outs.Line, Token: token})
			i = len(steps) - 1
		}
		steps[i].Actions = append(steps[i].Actions, a)
	}
	return steps
}

// agenticToken is whose authority gh-aw acts with. Without a token named, it
// takes the secret GH_AW_GITHUB_TOKEN when the repository has one, and
// GITHUB_TOKEN otherwise: which, the file cannot say. An output's own token
// stands before the one for all of them.
func agenticToken(token, app *yaml.Node, otherwise Token) Token {
	switch {
	case app != nil:
		return TokenOther
	case token != nil:
		return tokenOf(token.Value)
	}
	return otherwise
}
