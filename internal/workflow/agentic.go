package workflow

import (
	"bytes"
	"os"
	"slices"
	"strings"

	"github.com/boykush/livw/internal/catalog"
	"gopkg.in/yaml.v3"
)

// An agentic workflow (https://github.github.com/gh-aw/) is written as Markdown:
// its settings in a frontmatter, the agent's instructions below it. livw reads
// the frontmatter a person writes, not the .lock.yml gh-aw compiles from it.
const agenticExt = ".md"

// AgentJob is the id of the job the agent runs in, the rule its safe outputs
// make, and activation that of the one gh-aw puts before every other.
const (
	AgentJob   = "agent"
	activation = "activation"
)

// builtin are the jobs gh-aw makes itself, with the one that stands for each
// here. An entry for one under jobs: adds to it, and is no job of its own.
var builtin = map[string]string{
	"pre_activation": activation, activation: activation,
	AgentJob: AgentJob, "detection": AgentJob, "safe_outputs": AgentJob, "conclusion": AgentJob,
}

// frontmatter cuts a Markdown file down to its frontmatter, the opening ---
// kept so that its lines are the file's. ok is false when there is none.
func frontmatter(data []byte) ([]byte, bool) {
	n := 0
	for line := range bytes.Lines(data) {
		mark := string(bytes.TrimRight(line, " \t\r\n")) == "---"
		if n == 0 && !mark {
			return nil, false
		}
		if n > 0 && mark {
			return data[:n], true
		}
		n += len(line)
	}
	return nil, false
}

// compiled says whether a file is the .lock.yml gh-aw compiles from a source
// beside it, which says the same in words nobody wrote.
func compiled(entries []os.DirEntry, name string) bool {
	base, ok := strings.CutSuffix(name, ".lock.yml")
	return ok && slices.ContainsFunc(entries, func(e os.DirEntry) bool { return e.Name() == base+agenticExt })
}

// events leaves of an agentic workflow's on: what starts it: GitHub's events,
// and gh-aw's own commands. The other keys there are settings, such as roles:
// and reaction:.
func events(on *yaml.Node) *yaml.Node {
	if on.Kind != yaml.MappingNode {
		return on
	}
	out := *on
	out.Content = nil
	for k, v := range pairs(on) {
		if _, ok := catalog.Events[k.Value]; ok || k.Value == "slash_command" || k.Value == "label_command" {
			out.Content = append(out.Content, k, v)
		}
	}
	return &out
}

// agentic reads the jobs of an agentic workflow. gh-aw tests the workflow's if:
// and names: in a job before all the others; the agent is one job, which does
// the safe outputs it is allowed; and those under jobs: are any workflow's.
func (r *reader) agentic(w *Workflow, root *yaml.Node, env scope) {
	first := &Job{ID: activation, Name: activation, Line: root.Line}
	agent := &Job{ID: AgentJob, Name: w.Name, Purpose: w.Purpose, Line: root.Line, Needs: []string{activation}, Agent: true}
	if n := get(root, "description"); n != nil && strings.TrimSpace(n.Value) != "" {
		agent.Name = strings.Join(strings.Fields(n.Value), " ")
	}
	if n := get(root, "if"); n != nil {
		first.Line = n.Line
	}
	// The agent shows the condition as its own, though it is tested before it.
	agent.If, first.cond = r.cond(get(root, "if"))
	if names := labelNames(get(root, "on")); names != "" {
		_, first.cond = both(agent.If, names)
	}
	if outs := get(root, "safe-outputs"); outs != nil {
		agent.Line = outs.Line
		agent.Steps = r.safeOutputs(outs, onlyPRs(w.Triggers))
	}

	var custom []*Job
	for id, n := range pairs(get(root, "jobs")) {
		if _, ok := builtin[id.Value]; ok {
			if id.Value == AgentJob {
				agent.Needs = append(agent.Needs, strs(get(n, "needs"))...)
				if test := get(n, "if"); test != nil {
					var own string
					own, agent.cond = r.cond(test)
					agent.If, _ = both(agent.If, own)
				}
			}
			continue
		}
		j := r.job(id, n, env)
		var needs []string
		for _, need := range j.Needs {
			if stands, ok := builtin[need]; ok {
				need = stands
			}
			if !slices.Contains(needs, need) {
				needs = append(needs, need)
			}
		}
		if j.Needs = needs; len(needs) == 0 {
			j.Needs = []string{activation}
		}
		custom = append(custom, j)
	}
	// The agent waits for every job that does not wait for it.
	for _, j := range custom {
		if !waitsFor(j, AgentJob, custom, nil) && !slices.Contains(agent.Needs, j.ID) {
			agent.Needs = append(agent.Needs, j.ID)
		}
	}
	w.Jobs = append([]*Job{first, agent}, custom...)
}

// waitsFor says whether a job waits for another, by itself or through others.
func waitsFor(j *Job, id string, jobs []*Job, seen []string) bool {
	for _, need := range j.Needs {
		if need == id {
			return true
		}
		if slices.Contains(seen, need) {
			continue
		}
		seen = append(seen, need)
		if i := slices.IndexFunc(jobs, func(x *Job) bool { return x.ID == need }); i >= 0 && waitsFor(jobs[i], id, jobs, seen) {
			return true
		}
	}
	return false
}

// labelNames is the condition gh-aw compiles names: into, the labels it adds to
// an issue's or a pull request's trigger. It leaves the other activities be.
func labelNames(on *yaml.Node) string {
	var all []string
	for event, n := range pairs(on) {
		if event.Value != "issues" && event.Value != "pull_request" {
			continue
		}
		var tests []string
		for _, name := range strs(get(n, "names")) {
			tests = append(tests, "github.event.label.name == '"+strings.ReplaceAll(name, "'", "''")+"'")
		}
		if len(tests) > 0 {
			all = append(all, "(github.event_name != '"+event.Value+"' || github.event.action != 'labeled' && github.event.action != 'unlabeled' || "+strings.Join(tests, " || ")+")")
		}
	}
	return strings.Join(all, " && ")
}

// onlyPRs says whether a workflow starts on nothing but a pull request, so that
// what it does to an issue or a pull request it does to the latter.
func onlyPRs(triggers []Trigger) bool {
	return len(triggers) > 0 && !slices.ContainsFunc(triggers, func(t Trigger) bool {
		return !strings.HasPrefix(t.Event, "pull_request")
	})
}

// safeOutputs are the steps the agent's job takes: what the agent may do, one
// step for each token gh-aw does it with.
func (r *reader) safeOutputs(outs *yaml.Node, pr bool) []*Step {
	shared := agenticToken(outs, TokenUnknown)
	var steps []*Step
	for name, n := range pairs(outs) {
		if n.Value == "false" {
			continue // turned off
		}
		settings := map[string][]string{}
		for k, v := range pairs(n) {
			settings[k.Value] = strs(v)
		}
		op, ok := catalog.SafeOutput(name.Value, settings, pr)
		if !ok {
			continue
		}
		a := Action{Op: op, Raw: "safe-outputs." + name.Value, Line: name.Line, May: true, Purpose: paragraph(name.HeadComment)}
		if a.Purpose == "" {
			r.report(a.Line, false, "no comment says what `%s` is for", a.Raw)
		}
		token := agenticToken(n, shared)
		i := slices.IndexFunc(steps, func(s *Step) bool { return s.Token == token })
		if i < 0 {
			i = len(steps)
			steps = append(steps, &Step{Line: name.Line, Token: token})
		}
		steps[i].Actions = append(steps[i].Actions, a)
	}
	return steps
}

// agenticToken is whose authority gh-aw acts with, by the github-app or
// github-token set beside the outputs or in one of them. Where neither is,
// gh-aw takes the secret GH_AW_GITHUB_TOKEN if the repository has one and
// GITHUB_TOKEN if not: which, the file cannot say.
func agenticToken(n *yaml.Node, otherwise Token) Token {
	if get(n, "github-app") != nil {
		return TokenOther
	}
	if token := get(n, "github-token"); token != nil {
		return tokenOf(token.Value)
	}
	return otherwise
}
