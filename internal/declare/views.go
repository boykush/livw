package declare

import (
	"fmt"
	"slices"
	"strings"

	"github.com/boykush/livw/internal/workflow"
	"gopkg.in/yaml.v3"
)

// Layouts are the layouts a view can have, as a declaration names them, with
// the API's name for each.
var Layouts = map[string]string{"board": "BOARD_LAYOUT", "table": "TABLE_LAYOUT", "roadmap": "ROADMAP_LAYOUT"}

// View is the declaration of one view of a Project. Number alone finds the
// view; a nil Name, Layout or Filter leaves that of the view as it is.
type View struct {
	File   string
	Number int
	Name   *string
	// Layout is the API's name, such as BOARD_LAYOUT.
	Layout *string
	Filter *string
	// FilterLine is where the filter is written.
	FilterLine int
}

// ParseView reads the declaration of a view.
func ParseView(file string, data []byte) (View, []workflow.Problem) {
	v := View{File: file}
	var problems []workflow.Problem
	report := func(line int, format string, args ...any) {
		problems = append(problems, workflow.Problem{File: file, Line: line, Message: fmt.Sprintf(format, args...)})
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		report(1, "%v", err)
		return v, problems
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		report(1, "a view is a mapping with number, name, layout and filter")
		return v, problems
	}
	top := doc.Content[0]
	for i := 0; i+1 < len(top.Content); i += 2 {
		k, n := top.Content[i], top.Content[i+1]
		if n.Kind != yaml.ScalarNode {
			report(n.Line, "%s is not text", k.Value)
			continue
		}
		switch k.Value {
		case "number":
			if err := n.Decode(&v.Number); err != nil || v.Number <= 0 {
				report(n.Line, "number %q is not a view's number, as in its URL", n.Value)
				v.Number = -1
			}
		case "name":
			s := strings.TrimSpace(n.Value)
			if s == "" {
				report(n.Line, "a view's name cannot be empty")
				continue
			}
			v.Name = &s
		case "layout":
			l, ok := Layouts[n.Value]
			if !ok {
				report(n.Line, "layout %q is not board, table or roadmap", n.Value)
				continue
			}
			v.Layout = &l
		case "filter":
			s := n.Value
			v.Filter, v.FilterLine = &s, n.Line
		default:
			report(k.Line, "unknown key %q: a view has number, name, layout and filter", k.Value)
		}
	}
	if v.Number == 0 {
		report(top.Line, "a view needs a number, as in its URL: livw finds a view by it and never creates one")
	}
	return v, problems
}

// Term is one qualifier of a view's filter, such as status:Todo,Done.
type Term struct {
	Key    string
	Values []string
	Not    bool
}

// Terms reads the qualifiers of a filter as GitHub's filter box takes it:
// space-separated key:value terms, - before one to negate it, values parted
// by commas and quoted when they hold a space. Free text is left out.
func Terms(filter string) []Term {
	var out []Term
	for _, word := range words(filter) {
		t := Term{}
		if strings.HasPrefix(word, "-") {
			t.Not, word = true, word[1:]
		}
		k, v, ok := strings.Cut(word, ":")
		if !ok || k == "" || strings.HasPrefix(k, `"`) {
			continue
		}
		t.Key = strings.ToLower(k)
		for _, s := range splitOutside(v, ',') {
			if s = strings.Trim(s, `"`); s != "" {
				t.Values = append(t.Values, s)
			}
		}
		out = append(out, t)
	}
	return out
}

// words cuts at spaces outside quotes.
func words(s string) []string {
	var out []string
	for _, w := range splitOutside(s, ' ') {
		if w != "" {
			out = append(out, w)
		}
	}
	return out
}

func splitOutside(s string, sep rune) []string {
	var out []string
	var b strings.Builder
	quoted := false
	for _, c := range s {
		switch {
		case c == '"':
			quoted = !quoted
			b.WriteRune(c)
		case c == sep && !quoted:
			out = append(out, b.String())
			b.Reset()
		default:
			b.WriteRune(c)
		}
	}
	return append(out, b.String())
}

// CheckFilter reports the values a view's filter gives a declared field or a
// label that are not declared. labels is nil when no labels are declared.
func CheckFilter(p Project, v View, labels []Label) []workflow.Problem {
	if v.Filter == nil {
		return nil
	}
	var problems []workflow.Problem
	for _, t := range Terms(*v.Filter) {
		if t.Key == "label" && labels != nil {
			for _, val := range t.Values {
				if _, ok := Find(labels, val); !ok && !strings.Contains(val, "*") {
					problems = append(problems, workflow.Problem{File: v.File, Line: v.FilterLine,
						Message: fmt.Sprintf("the filter names label %q, which %s does not declare", val, LabelsFile)})
				}
			}
			continue
		}
		i := slices.IndexFunc(p.Fields, func(f Field) bool { return filterKey(f.Name) == t.Key })
		if i < 0 {
			continue
		}
		f := p.Fields[i]
		for _, val := range t.Values {
			if strings.Contains(val, "*") {
				continue
			}
			if !slices.ContainsFunc(f.Options, func(o Option) bool { return strings.EqualFold(o.Name, val) }) {
				problems = append(problems, workflow.Problem{File: v.File, Line: v.FilterLine,
					Message: fmt.Sprintf("the filter names %s %q, which %s does not declare", f.Name, val, p.File)})
			}
		}
	}
	return problems
}

// filterKey is how the filter box names a field: lower case, a space as -.
func filterKey(field string) string {
	return strings.ReplaceAll(strings.ToLower(field), " ", "-")
}
