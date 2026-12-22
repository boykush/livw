package expr

import (
	"strings"
	"testing"
)

func TestTerms(t *testing.T) {
	show := func(o Operand) string {
		if o.Path != "" {
			return o.Path
		}
		return "'" + o.Value + "'"
	}
	for src, want := range map[string]string{
		"":                       "",
		"a.b == 'x'":             "[a.b is 'x']",
		"'x' != a.b && 3 < a.n":  "[a.b is-not 'x'] and [a.n > '3']",
		"!contains(a.body, 'x')": "[a.body has-not 'x']",
		"!a.pr && a.x != ''":     "[a.pr unset] and [a.x set]",
		"a == 'x' && b || c":     "( [a is 'x'] and [b set] ) or [c set]",
		"a && (b || c) && d":     "[a set] and ( [b set] or [c set] ) and [d set]",
		"!(a && b)":              "not ( [a set] and [b set] )",
		"!(a == 'x')":            "[a is-not 'x']",
		"!startsWith(a, 'x')":    "[a starts-not 'x']",
		"a.login == b.login":     "[a.login is b.login]",
		"!cancelled() && a":      "not cancelled and [a set]",
		"success() || always()":  "success or always",
		"failure()":              "failure",
		"contains(join(github.event.issue.labels.*.name, ','), 'ready')": "[github.event.issue.labels.*.name has 'ready']",
		"contains(toJSON(github.event.issue.labels.*.name), 'ready')":    "[github.event.issue.labels.*.name has 'ready']",
		"contains('opened,edited', github.event.action)":                 "[github.event.action in 'opened,edited']",
		"!contains('a,b', x.y)": "[x.y in-not 'a,b']",
		"GitHub.Event.Label.Name == 'x' && startswith(github.event.label.name, 'a')": "[github.event.label.name is 'x'] and [github.event.label.name starts 'a']",
		"Vars.MyVar == 'x' && github.event.inputs.MyInput == 'y'":                    "[vars.MyVar is 'x'] and [github.event.inputs.MyInput is 'y']",
		"contains(toJSON(a),'x')":                  "contains(toJSON(a), 'x')",
		`!contains(fromJSON('["x","y"]'), a.type)`: "[a.type none 'x' 'y']",
	} {
		e, err := Parse(src)
		if err != nil {
			t.Fatal(src, err)
		}
		var got []string
		for _, x := range e.Terms() {
			switch {
			case x.Op == Code:
				got = append(got, x.Code)
			case x.Left == (Operand{}):
				got = append(got, string(x.Op))
			default:
				s := x.Left.Path + " " + string(x.Op)
				for _, o := range x.Right {
					s += " " + show(o)
				}
				got = append(got, "["+s+"]")
			}
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%s\n got %s\nwant %s", src, s, want)
		}
	}
}
