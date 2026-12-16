package expr

import (
	"slices"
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
	for _, src := range []string{"a ==", "(a", "contains(a, 'b'", "'a", "a b", "a = b"} {
		if _, err := Parse(src); err == nil {
			t.Errorf("%q was read", src)
		}
	}
}

func TestTests(t *testing.T) {
	for src, want := range map[string][]Test{
		"github.event.label.name == 'a' || 'b' != github.event.label.name":               {{Path: "github.event.label.name", Value: "a"}, {Path: "github.event.label.name", Value: "b"}},
		"!contains(github.event.issue.labels.*.name, 'bug')":                             {{Path: "github.event.issue.labels.*.name", Value: "bug"}},
		"contains(fromJSON('[\"x\",\"y\"]'), github.event.issue.type.name)":              {{Path: "github.event.issue.type.name", Value: "x"}, {Path: "github.event.issue.type.name", Value: "y"}},
		"contains(github.event.issue.body, 'steps') && github.event.a == github.event.b": nil,
	} {
		e, err := Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		if got := e.Tests(); !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", src, got, want)
		}
	}
}
