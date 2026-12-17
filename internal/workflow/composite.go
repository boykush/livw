package workflow

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/boykush/livw/internal/expr"
	"gopkg.in/yaml.v3"
)

// steps reads a step, and in its place the steps of a composite action it uses
// from the repository itself. An action somewhere else is not fetched, and one
// with a note above it is what the note says.
func (r *reader) steps(n *yaml.Node, env scope) []*Step {
	s := r.step(n, env)
	uses := get(n, "uses")
	if uses == nil || len(s.Actions) > 0 || r.root == "" || !strings.HasPrefix(uses.Value, "./") {
		return []*Step{s}
	}
	inner := r.composite(uses.Value, get(n, "with"), env.with(get(n, "env")))
	if len(inner) == 0 {
		return []*Step{s}
	}
	for _, in := range inner {
		in.If, in.Cond = both(s.If, in.If)
	}
	return inner
}

// composite reads the steps of the composite action in a directory, with what
// the caller passes in written where the action asks for its inputs. An action
// that comes back to itself is not opened again.
func (r *reader) composite(dir string, with *yaml.Node, env scope) []*Step {
	if !filepath.IsLocal(dir) {
		return nil
	}
	var file string
	var data []byte
	for _, name := range []string{"action.yml", "action.yaml"} {
		file = filepath.ToSlash(filepath.Join(dir, name))
		var err error
		if data, err = os.ReadFile(filepath.Join(r.root, file)); err == nil {
			break
		}
	}
	var doc yaml.Node
	if slices.Contains(r.within, file) || data == nil || yaml.Unmarshal(data, &doc) != nil || len(doc.Content) == 0 {
		return nil
	}
	root := doc.Content[0]
	runs := get(root, "runs")
	if using := get(runs, "using"); using == nil || using.Value != "composite" {
		return nil
	}
	inputs := map[string]string{}
	for name, in := range pairs(get(root, "inputs")) {
		if d := get(in, "default"); d != nil {
			inputs[name.Value] = d.Value
		}
	}
	for name, v := range pairs(with) {
		inputs[name.Value] = v.Value
	}

	sub := &reader{root: r.root, file: file, within: append(slices.Clone(r.within), file)}
	var out []*Step
	if steps := get(runs, "steps"); steps != nil {
		for _, n := range steps.Content {
			fill(n, inputs)
			out = append(out, sub.steps(n, env)...)
		}
	}
	for _, s := range out {
		for i := range s.Actions {
			if s.Actions[i].File == "" {
				s.Actions[i].File = file
			}
		}
	}
	r.problems = append(r.problems, sub.problems...)
	return out
}

var input = regexp.MustCompile(`\$\{\{\s*inputs\.([\w-]+)\s*\}\}`)

// fill writes the inputs that are known into every value under a step. One
// nobody gives stays as it is written.
func fill(n *yaml.Node, inputs map[string]string) {
	if n.Kind == yaml.ScalarNode {
		n.Value = input.ReplaceAllStringFunc(n.Value, func(e string) string {
			if v, ok := inputs[input.FindStringSubmatch(e)[1]]; ok {
				return v
			}
			return e
		})
	}
	for _, c := range n.Content {
		fill(c, inputs)
	}
}

// both is the condition of a step inside an action: its own, and that of the
// step that uses the action.
func both(outer, inner string) (string, expr.Expr) {
	src := inner
	switch {
	case outer == "":
	case inner == "":
		src = outer
	default:
		src = "(" + bare(outer) + ") && (" + bare(inner) + ")"
	}
	e, err := expr.Parse(src)
	if err != nil {
		return src, expr.Expr{}
	}
	return src, e
}

// bare is a condition without the ${{ }} around it.
func bare(src string) string {
	src = strings.TrimSpace(src)
	if strings.HasPrefix(src, "${{") && strings.HasSuffix(src, "}}") && strings.Count(src, "${{") == 1 {
		return strings.TrimSpace(src[3 : len(src)-2])
	}
	return src
}
