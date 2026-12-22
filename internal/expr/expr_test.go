package expr

import (
	"strings"
	"testing"
)

type env struct{}

func (env) Lookup(path string) Value {
	switch path {
	case "github.event.action":
		return Str("labeled")
	case "github.event.label.name":
		return Value{Known: true, Other: true}
	case "github.event.issue.pull_request":
		return Null
	}
	return Value{}
}

func (env) Has(_, item string) Tri {
	switch item {
	case "bug":
		return True
	case "feature":
		return False
	}
	return Unknown
}

func TestEval(t *testing.T) {
	for src, want := range map[string]Tri{
		"":                                 True,
		"github.event.action == 'labeled'": True,
		"${{ github.event.action == 'LABELED' }}":                                 True,
		"github.event.action != 'labeled'":                                        False,
		"github.actor == 'me'":                                                    Unknown,
		"github.actor == 'me' && github.event.action == 'x'":                      False,
		"github.actor == 'me' || github.event.action == 'labeled'":                True,
		"!github.event.issue.pull_request":                                        True,
		"contains(github.event.issue.labels.*.name, 'bug')":                       True,
		"!contains(github.event.issue.labels.*.name, 'bug')":                      False,
		"contains(github.event.issue.labels.*.name, 'feature')":                   False,
		"contains(github.event.issue.labels.*.name, 'p1')":                        Unknown,
		"github.event.label.name == 'triage'":                                     False,
		"startsWith(github.event.label.name, 'area/')":                            Unknown,
		"contains(fromJSON('[\"opened\",\"labeled\"]'), github.event.action)":     True,
		"contains(fromJSON('[\"triage\"]'), github.event.label.name)":             False,
		"fromJSON(github.event.inputs.x || '{}').a[0].b == 'y'":                   Unknown,
		"always() && (github.event.action == 'x' || github.event.action == 'y')":  False,
		"github.event.client_payload['it''s'] == 1 && steps.a-b.outputs.n >= 2.5": Unknown,
		"github.event.label.name != 'x'":                                          True,
		"success() && github.event.action == 'labeled'":                           Unknown,
		// Numbers as GitHub writes them.
		"0xff == 255 && 0o17 == 15 && -2.99e-2 < 0 && 1e3 == 1000 && +1 == 1": True,
		"Infinity > 1e300 && -Infinity < 0":                                   True,
		// Values of different types are compared as numbers.
		"null == ''":                         True,
		"null == 0 && false == 0":            True,
		"'1' == 1 && true == 1":              True,
		"' 0x10 ' == 16":                     True,
		"'abc' == 0":                         False,
		"'true' == true":                     False,
		"fromJSON('[1]') == 1":               False,
		"fromJSON('[1]') == fromJSON('[1]')": Unknown,
		// Order: strings by letter whatever their case, the rest as numbers.
		"'B' > 'a' && 'a' < 'B' && 'abc' <= 'ABC'": True,
		"2 >= '2' && null < 1 && true > false":     True,
		"NaN < 1 || NaN >= NaN || 'x' > 0":         False,
		"fromJSON('[1]') < 2":                      False,
		"github.actor < 'm'":                       Unknown,
		// && and || give one of their sides.
		"(github.event.action == 'labeled' && 'x' || 'y') == 'x'": True,
		"(github.event.action == 'opened' && 'x' || 'y') == 'y'":  True,
		"(github.actor == 'me' && 'x' || 'y') == 'x'":             Unknown,
		"(github.event.action || 'none') == 'labeled'":            True,
		// case() gives the value after the first predicate that holds.
		"case(github.event.action == 'labeled', 'a', 'b') == 'a'":                                  True,
		"case(github.event.action == 'x', 'a', github.event.action == 'labeled', 'b', 'c') == 'b'": True,
		"case(github.event.action == 'x', 'a', 'c') == 'c'":                                        True,
		"case(github.actor == 'me', 'a', 'b') == 'a'":                                              Unknown,
		// A list joined into one string holds a word an item is, and may hold one none is.
		"contains(join(github.event.issue.labels.*.name, ','), 'bug')":     True,
		"contains(toJSON(github.event.issue.labels.*.name), 'bug')":        True,
		"contains(join(github.event.issue.labels.*.name, ','), 'feature')": Unknown,
		"!contains(toJSON(github.event.issue.labels.*.name), 'feature')":   Unknown,
		// A property looked for in a string written out.
		"contains('opened,labeled', github.event.action)": True,
		"contains('opened,closed', github.event.action)":  False,
		// GitHub reads the names of contexts, properties and functions whatever their case.
		"GitHub.Event.Action == 'labeled' && STARTSWITH(github.EVENT.action, 'lab')": True,
		"Contains(GITHUB.event.issue.labels.*.NAME, 'feature')":                      False,
	} {
		e, err := Parse(src)
		if err != nil {
			t.Errorf("%s: %v", src, err)
		} else if got := e.Eval(env{}); got != want {
			t.Errorf("%s: got %v, want %v", src, got, want)
		}
	}
}

func TestParseRefusesBrokenConditions(t *testing.T) {
	for _, src := range []string{"a ==", "(a", "contains(a, 'b'", "'a", "a b", "a = b", "0xg == 1", "1x"} {
		if _, err := Parse(src); err == nil {
			t.Errorf("%q was read", src)
		}
	}
}

// ${{ }} round a part of a condition makes GitHub read the whole as text,
// which always holds: the error says so, and how to write it.
func TestParseExplainsAPartialExpression(t *testing.T) {
	for _, src := range []string{
		"${{ github.actor == 'a' }} && ${{ github.event.action == 'b' }}",
		"${{ github.event.label.name }} == 'y'",
		"github.actor == 'a' && ${{ github.event.action == 'b' }}",
	} {
		_, err := Parse(src)
		if err == nil || !strings.Contains(err.Error(), "always holds") || !strings.Contains(err.Error(), "one ${{ }}") {
			t.Errorf("%s: %v", src, err)
		}
	}
	if _, err := Parse("${{ github.event.comment.body == '${{' }}"); err != nil {
		t.Errorf("a string holding ${{ was refused: %v", err)
	}
}
