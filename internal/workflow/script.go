package workflow

import (
	"regexp"
	"slices"
	"strings"

	"github.com/boykush/livw/internal/catalog"
	"mvdan.cc/sh/v3/syntax"
)

// note is a livw comment and the comment lines right below it.
type note struct {
	op      string // what livw[…] names, empty when the script is to say
	purpose string
	line    int
	end     int // its last line
}

var (
	comment = regexp.MustCompile(`^\s*(?:#|//)\s?(.*?)\s*$`)
	// The last "]:" closes the operation, since one may hold a labels[]= of its own.
	marker = regexp.MustCompile(`^\s*livw(?:\[(.*)\])?:\s*(.*)$`)
)

// notesIn finds the notes among the lines. first is the line number of lines[0].
func notesIn(lines []string, first int) []note {
	var out []note
	open := false
	for i, l := range lines {
		c := comment.FindStringSubmatch(l)
		if c == nil {
			open = false
			continue
		}
		if m := marker.FindStringSubmatch(c[1]); m != nil {
			out = append(out, note{op: m[1], purpose: m[2], line: first + i, end: first + i})
			open = true
		} else if open {
			last := &out[len(out)-1]
			last.purpose = join(last.purpose, c[1])
			last.end = first + i
		}
	}
	return out
}

// named reads a note that has to name its operation itself, because livw does
// not read what it sits above.
func (r *reader) named(n note) []Action {
	if n.op == "" {
		r.report(n.line, true, "livw does not read what is below this comment: name the operation with livw[…]")
		return nil
	}
	op, err := catalog.Parse(n.op)
	if err != nil {
		r.report(n.line, true, "%v", err)
		return nil
	}
	return []Action{{Op: op, Raw: n.op, Purpose: n.purpose, Line: n.line}}
}

// call is one command in a shell script, with its words as far as they can be
// told without running it.
type call struct {
	args []string
	line int
}

// shell reads a script for the gh commands it runs. A note belongs to the
// statement that starts on the line below it: one that names no operation says
// what the statement's first call is for, and one that does stands in for all.
// It also gives the workflows the script starts with gh workflow run.
func (r *reader) shell(script string, first int, env scope) ([]Action, []Dispatch) {
	src, exprs := hideExpressions(script)
	file, err := syntax.NewParser(syntax.KeepComments(true)).Parse(strings.NewReader(src), "")
	if err != nil {
		r.report(first, false, "livw cannot read this script: %v", err)
		var out []Action
		for _, n := range notesIn(strings.Split(script, "\n"), first) {
			if n.op != "" {
				out = append(out, r.named(n)...)
			}
		}
		return out, nil
	}

	// Lines that are comments to the shell, so text in a heredoc is not.
	lines := make([]string, strings.Count(script, "\n")+1)
	statements := map[int]*syntax.Stmt{}
	var calls []call
	words := &words{env: env, exprs: exprs}
	syntax.Walk(file, func(node syntax.Node) bool {
		switch x := node.(type) {
		case *syntax.Comment:
			if i := int(x.Hash.Line()) - 1; strings.HasPrefix(strings.TrimSpace(strings.Split(src, "\n")[i]), "#") {
				lines[i] = "#" + words.restore(x.Text)
			}
		case *syntax.Stmt:
			at := int(x.Pos().Line())
			if _, ok := statements[at]; !ok {
				statements[at] = x
			}
		case *syntax.CallExpr:
			if args := command(words.all(x.Args)); args != nil {
				calls = append(calls, call{args, int(x.Pos().Line())})
			}
		}
		return true
	})

	notes := notesIn(lines, 1)
	var out []Action
	done := map[int]bool{}
	for i, n := range notes {
		below := n.end + 1
		for _, next := range notes[i+1:] {
			if next.line == below {
				below = next.end + 1
			}
		}
		var within []int
		if stmt := statements[below]; stmt != nil {
			for j, c := range calls {
				if !done[j] && c.line >= int(stmt.Pos().Line()) && c.line <= int(stmt.End().Line()) {
					within = append(within, j)
				}
			}
		}
		at := n.line + first - 1
		if n.op != "" {
			for _, j := range within {
				done[j] = true
			}
			n.line = at
			out = append(out, r.named(n)...)
			continue
		}
		wrote := false
		for _, j := range within {
			if a, ok := r.action(calls[j], first, n.purpose); ok {
				out = append(out, a)
				done[j], wrote = true, true
				break
			}
			done[j] = true
		}
		if !wrote {
			r.report(at, true, "no call about issues starts below this comment: move it, or name the operation with livw[…]")
		}
	}
	for j, c := range calls {
		if done[j] {
			continue
		}
		// Looking something up is worth drawing only when it says which issues.
		if a, ok := r.action(c, first, ""); ok && (a.Writes() || a.Op.Effects[0].Arg != "") {
			out = append(out, a)
		}
	}
	slices.SortStableFunc(out, func(a, b Action) int { return a.Line - b.Line })
	var starts []Dispatch
	for _, c := range calls {
		if d, ok := dispatched(c.args); ok {
			d.Line = c.line + first - 1
			starts = append(starts, d)
		}
	}
	return out, starts
}

// runFlags are the options of gh workflow run that take a value.
var runFlags = []string{"-r", "--ref", "-f", "--raw-field", "-F", "--field", "-R", "--repo"}

// dispatched reads the workflow a call starts: gh workflow run, by its file or
// its name, or the API that dispatches one by its file. It reads too the
// repository_dispatch the API raises, by its event_type. One known only when
// the script runs, or in another repository, is no workflow livw can follow.
func dispatched(args []string) (Dispatch, bool) {
	if len(args) > 2 && args[1] == "api" {
		return requested(args[2:])
	}
	name, ok := run(args)
	return Dispatch{Workflow: name}, ok
}

// run reads the workflow gh workflow run starts.
func run(args []string) (string, bool) {
	if len(args) < 4 || args[1] != "workflow" || args[2] != "run" {
		return "", false
	}
	var name string
	for i := 3; i < len(args); i++ {
		a := args[i]
		flag, value, inline := strings.Cut(a, "=")
		switch {
		case slices.Contains(runFlags, flag):
			if !inline {
				if i+1 >= len(args) {
					return "", false
				}
				i++
				value = args[i]
			}
			if (flag == "-R" || flag == "--repo") && !repoVar.MatchString(value) {
				return "", false
			}
		case strings.HasPrefix(a, "-"):
		case name == "":
			name = a
		}
	}
	if name == "" || strings.Contains(name, "$") {
		return "", false
	}
	return name, true
}

var (
	workflowDispatch = "/repos/{owner}/{repo}/actions/workflows/{workflow_id}/dispatches"
	repoDispatch     = "/repos/{owner}/{repo}/dispatches"
	ghRepo           = regexp.MustCompile(`^/repos/\$\{?GH_REPO\}?/`)
	workflowFile     = regexp.MustCompile(`^[^/$]+\.ya?ml$`)
)

// requested reads the arguments of gh api for a dispatch. A workflow named by
// its id says nothing of which one it is, so only one named by its file is
// followed.
func requested(args []string) (Dispatch, bool) {
	req, err := catalog.ReadAPI(args)
	if err != nil || req.Method != "POST" {
		return Dispatch{}, false
	}
	path := ghRepo.ReplaceAllString(req.Path, "/repos/{owner}/{repo}/")
	parts := strings.Split(path, "/")
	if len(parts) < 4 || parts[2] != "{owner}" || parts[3] != "{repo}" {
		return Dispatch{}, false
	}
	switch {
	case path == repoDispatch:
		types := req.Fields["event_type"]
		if len(types) != 1 || types[0] == "" || strings.Contains(types[0], "$") {
			return Dispatch{}, false
		}
		return Dispatch{Event: types[0]}, true
	case matchPath(workflowDispatch, path):
		if file := parts[6]; workflowFile.MatchString(file) {
			return Dispatch{Workflow: file}, true
		}
	}
	return Dispatch{}, false
}

// matchPath compares a path with a template whose {} stand for any segment.
func matchPath(template, path string) bool {
	t, p := strings.Split(template, "/"), strings.Split(path, "/")
	if len(t) != len(p) {
		return false
	}
	for i := range t {
		if !strings.HasPrefix(t[i], "{") && t[i] != p[i] {
			return false
		}
	}
	return true
}

// repoVar is the repository the workflow runs in, however a script writes it.
var repoVar = regexp.MustCompile(`^(\$\{\{\s*github\.repository\s*\}\}|\$\{?GITHUB_REPOSITORY\}?|\$\{?GH_REPO\}?)$`)

// action puts a call into words, or gives it back unread. ok is false when the
// call has nothing to do with issues.
func (r *reader) action(c call, first int, purpose string) (Action, bool) {
	a := Action{Raw: show(c.args), Purpose: purpose, Line: c.line + first - 1}
	if len(c.args) > 2 && c.args[1] == "api" && slices.Contains(c.args, "graphql") {
		names := catalog.Mutations(strings.Join(c.args, " "))
		if len(names) == 0 {
			return a, false
		}
		if slices.ContainsFunc(names, catalog.ProjectMutation) {
			r.report(a.Line, false, "livw does not read GraphQL: change the issue's place on a Project with gh project item-add, item-edit, item-archive and item-delete, which livw reads, or name the operation with livw[graphql %s]", names[0])
		} else {
			r.report(a.Line, false, "livw does not read GraphQL: name the operation with livw[graphql %s]", names[0])
		}
		a.Raw, a.Unread = "gh api graphql "+strings.Join(names, " "), true
		return a, true
	}
	op, ok, err := catalog.ParseCommand(c.args)
	if err != nil {
		r.report(a.Line, false, "livw cannot read `%s` (%v): name the operation with livw[…]", a.Raw, err)
		a.Unread = true
		return a, true
	}
	a.Op = op
	return a, ok
}

// command finds gh among the words of a command, where another program may be
// the one to run it.
func command(args []string) []string {
	if len(args) > 0 && slices.Contains([]string{"xargs", "command", "env", "timeout", "sudo"}, args[0]) {
		if i := slices.Index(args, "gh"); i > 0 {
			args = args[i:]
		}
	}
	if len(args) == 0 || args[0] != "gh" {
		return nil
	}
	return args
}

// show writes a call back on one line, with long texts cut short.
func show(args []string) string {
	var out []string
	for _, a := range args {
		a = strings.Join(strings.Fields(a), " ")
		if rs := []rune(a); len(rs) > 48 {
			a = string(rs[:47]) + "…"
		}
		if a == "" || strings.ContainsAny(a, " <>|&;*") {
			a = `"` + a + `"`
		}
		out = append(out, a)
	}
	return strings.Join(out, " ")
}

var expression = regexp.MustCompile(`(?s)\$\{\{.*?\}\}`)

const hidden = "__LIVW_"

// hideExpressions puts a plain word in place of each ${{ }}, which GitHub fills
// in before any shell sees the script.
func hideExpressions(src string) (string, []string) {
	var exprs []string
	return expression.ReplaceAllStringFunc(src, func(e string) string {
		exprs = append(exprs, e)
		return hidden + string(rune('a'+(len(exprs)-1)/26%26)) + string(rune('a'+(len(exprs)-1)%26)) + "_" + strings.Repeat("\\\n", strings.Count(e, "\n"))
	}), exprs
}

// words turns the words of a command into text. What only a run can tell stays
// as it is written, with its $.
type words struct {
	env   scope
	exprs []string
}

func (w *words) restore(s string) string {
	for i, e := range w.exprs {
		s = strings.ReplaceAll(s, hidden+string(rune('a'+i/26%26))+string(rune('a'+i%26))+"_", e)
	}
	return s
}

func (w *words) all(in []*syntax.Word) []string {
	var out []string
	for _, x := range in {
		out = append(out, w.restore(w.text(x.Parts)))
	}
	return out
}

func (w *words) text(parts []syntax.WordPart) string {
	var b strings.Builder
	for _, p := range parts {
		switch x := p.(type) {
		case *syntax.Lit:
			b.WriteString(unescape.ReplaceAllString(x.Value, "$1"))
		case *syntax.SglQuoted:
			b.WriteString(x.Value)
		case *syntax.DblQuoted:
			b.WriteString(w.text(x.Parts))
		case *syntax.ParamExp:
			b.WriteString(w.variable(x))
		default:
			b.WriteString("$(…)")
		}
	}
	return b.String()
}

var unescape = regexp.MustCompile(`(?s)\\(.)`)

// variable gives the value env: writes out for a variable, or its name.
func (w *words) variable(x *syntax.ParamExp) string {
	name := "$" + x.Param.Value
	v, ok := w.env[x.Param.Value]
	plain := x.Short || x.Exp == nil && x.Repl == nil && x.Slice == nil && x.Index == nil && !x.Length && !x.Excl
	switch {
	case !plain || !ok:
		return name
	case strings.TrimSpace(v) == "${{ github.repository }}":
		return v
	case strings.Contains(v, "${{"):
		return name
	}
	return v
}

var (
	octokit  = regexp.MustCompile(`\.(?:rest\.)?(issues|pulls)\.(\w+)\s*\(`)
	readOnly = regexp.MustCompile(`^(get|list|check)`)
)

// javascript reads the notes of a github-script step. The calls themselves are
// only counted, to ask for a note where one is missing.
func (r *reader) javascript(script string, first int) []Action {
	lines := strings.Split(script, "\n")
	notes := notesIn(lines, first)
	var out []Action
	for _, n := range notes {
		out = append(out, r.named(n)...)
	}
	used := 0
	for i, l := range lines {
		if comment.MatchString(l) {
			continue
		}
		var names []string
		for _, m := range octokit.FindAllStringSubmatch(l, -1) {
			if !readOnly.MatchString(m[2]) {
				names = append(names, m[1]+"."+m[2])
			}
		}
		names = append(names, catalog.Mutations(l)...)
		for _, name := range names {
			// Each call takes the notes written since the last one.
			before := used
			for used < len(notes) && notes[used].line < first+i {
				used++
			}
			if used > before {
				continue
			}
			r.report(first+i, false, "livw does not read JavaScript: name what %s does with livw[…]", name)
			out = append(out, Action{Raw: name, Line: first + i, Unread: true})
		}
	}
	slices.SortStableFunc(out, func(a, b Action) int { return a.Line - b.Line })
	return out
}
