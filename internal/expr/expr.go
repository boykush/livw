// Package expr reads the `if:` conditions of GitHub Actions well enough to say
// whether one can hold for a given event. Most of what a condition looks at is
// only known when it runs, so the answer has three values: an unknown is never
// taken for a no.
package expr

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Tri is the answer to whether a condition holds.
type Tri int

const (
	Unknown Tri = iota
	False
	True
)

// Value is what an expression came to. Known is false for anything only a run
// can tell. Other is a string known to be none of those the condition names.
type Value struct {
	Known bool
	Other bool
	V     any // nil, bool, float64, string or []any
}

// Str is a known string.
func Str(s string) Value { return Value{Known: true, V: s} }

// Null is a property the event does not carry.
var Null = Value{Known: true}

// Env answers for the contexts a condition reads.
type Env interface {
	// Lookup gives the value at a path such as "github.event.action".
	Lookup(path string) Value
	// Has says whether the list at a path, such as
	// "github.event.issue.labels.*.name", holds an item.
	Has(path, item string) Tri
}

type node struct {
	op   string // lit, path, call, !, &&, ||, ==, !=, <, <=, >, >=
	val  any
	name string
	args []*node
}

// Expr is a parsed condition. The zero value always holds.
type Expr struct{ root *node }

// Parse reads a condition, with or without its ${{ }}.
func Parse(src string) (Expr, error) {
	src = strings.TrimSpace(src)
	if strings.HasPrefix(src, "${{") && strings.HasSuffix(src, "}}") && strings.Count(src, "${{") == 1 {
		src = strings.TrimSpace(src[3 : len(src)-2])
	}
	if src == "" {
		return Expr{}, nil
	}
	toks, err := lex(src)
	if err != nil {
		return Expr{}, err
	}
	p := &parser{toks: toks}
	n, err := p.binary(0)
	if err != nil {
		return Expr{}, err
	}
	if p.pos < len(p.toks) {
		return Expr{}, fmt.Errorf("unexpected %q", p.peek().text)
	}
	return Expr{n}, nil
}

// Eval says whether the condition holds in env.
func (e Expr) Eval(env Env) Tri {
	if e.root == nil {
		return True
	}
	return truth(e.root, env)
}

// Compared lists the strings the condition compares the value at path with.
func (e Expr) Compared(path string) []string {
	var out []string
	add := func(v any) {
		if s, ok := v.(string); ok && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	e.walk(func(n *node) {
		switch {
		case n.op == "==" || n.op == "!=":
			for i := range 2 {
				if n.args[i].op == "path" && n.args[i].name == path && n.args[1-i].op == "lit" {
					add(n.args[1-i].val)
				}
			}
		case n.op == "call" && n.name == "contains" && len(n.args) == 2 && n.args[1].op == "path" && n.args[1].name == path:
			if list, ok := value(n.args[0], nil).V.([]any); ok {
				for _, v := range list {
					add(v)
				}
			}
		}
	})
	return out
}

// Asked lists the items the condition looks for in the list at path.
func (e Expr) Asked(path string) []string {
	var out []string
	e.walk(func(n *node) {
		if n.op != "call" || n.name != "contains" || len(n.args) != 2 || n.args[0].op != "path" || n.args[0].name != path {
			return
		}
		if s, ok := n.args[1].val.(string); ok && !slices.Contains(out, s) {
			out = append(out, s)
		}
	})
	return out
}

// Test is a property a condition looks at, and a value it looks for there.
type Test struct{ Path, Value string }

// Tests lists the words the condition compares a property with or looks for in
// a list. A search through text, such as an issue's body, is not one.
func (e Expr) Tests() []Test {
	var out []Test
	add := func(path string, values []string) {
		for _, v := range values {
			if t := (Test{path, v}); !slices.Contains(out, t) {
				out = append(out, t)
			}
		}
	}
	e.walk(func(n *node) {
		if n.op != "path" {
			return
		}
		add(n.name, e.Compared(n.name))
		if strings.Contains(n.name, ".*") {
			add(n.name, e.Asked(n.name))
		}
	})
	return out
}

// Calls says whether the condition calls a function, such as always().
func (e Expr) Calls(name string) bool {
	found := false
	e.walk(func(n *node) { found = found || n.op == "call" && n.name == name })
	return found
}

func (e Expr) walk(visit func(*node)) {
	var rec func(*node)
	rec = func(n *node) {
		if n == nil {
			return
		}
		visit(n)
		for _, a := range n.args {
			rec(a)
		}
	}
	rec(e.root)
}

func truth(n *node, env Env) Tri {
	switch n.op {
	case "!":
		return not(truth(n.args[0], env))
	case "&&":
		a, b := truth(n.args[0], env), truth(n.args[1], env)
		if a == False || b == False {
			return False
		}
		if a == True && b == True {
			return True
		}
		return Unknown
	case "||":
		a, b := truth(n.args[0], env), truth(n.args[1], env)
		if a == True || b == True {
			return True
		}
		if a == False && b == False {
			return False
		}
		return Unknown
	case "==":
		return equal(value(n.args[0], env), value(n.args[1], env))
	case "!=":
		return not(equal(value(n.args[0], env), value(n.args[1], env)))
	case "call":
		return call(n, env)
	case "lit", "path":
		v := value(n, env)
		if !v.Known {
			return Unknown
		}
		return tri(truthy(v))
	}
	return Unknown
}

func call(n *node, env Env) Tri {
	if len(n.args) != 2 {
		return Unknown
	}
	if n.name == "contains" && n.args[0].op == "path" && strings.Contains(n.args[0].name, ".*") {
		if item, ok := value(n.args[1], env).V.(string); ok && env != nil {
			return env.Has(n.args[0].name, item)
		}
		return Unknown
	}
	a, b := value(n.args[0], env), value(n.args[1], env)
	if !a.Known || !b.Known {
		return Unknown
	}
	if list, ok := a.V.([]any); ok && n.name == "contains" {
		for _, v := range list {
			if equal(Value{Known: true, V: v}, b) == True {
				return True
			}
		}
		return False
	}
	if a.Other || b.Other {
		return Unknown
	}
	x, okx := a.V.(string)
	y, oky := b.V.(string)
	if !okx || !oky {
		return Unknown
	}
	x, y = strings.ToLower(x), strings.ToLower(y)
	switch n.name {
	case "contains":
		return tri(strings.Contains(x, y))
	case "startsWith":
		return tri(strings.HasPrefix(x, y))
	case "endsWith":
		return tri(strings.HasSuffix(x, y))
	}
	return Unknown
}

func value(n *node, env Env) Value {
	switch n.op {
	case "lit":
		return Value{Known: true, V: n.val}
	case "path":
		if env != nil {
			return env.Lookup(n.name)
		}
	case "call":
		if n.name == "fromJSON" && len(n.args) == 1 {
			if s, ok := value(n.args[0], env).V.(string); ok {
				var v any
				if json.Unmarshal([]byte(s), &v) == nil {
					return Value{Known: true, V: v}
				}
			}
		}
	}
	return Value{}
}

// equal compares the way GitHub does where that is certain: strings ignore
// case. Values of different types are coerced at run time, so they stay unknown,
// save that a missing property never equals a word.
func equal(a, b Value) Tri {
	if !a.Known || !b.Known {
		return Unknown
	}
	if a.Other || b.Other {
		return False
	}
	if x, ok := a.V.(string); ok {
		if y, ok := b.V.(string); ok {
			return tri(strings.EqualFold(x, y))
		}
		if b.V == nil && x != "" {
			return False
		}
		return Unknown
	}
	if a.V == nil {
		if s, ok := b.V.(string); ok && s != "" {
			return False
		}
		if b.V == nil {
			return True
		}
		return Unknown
	}
	if x, ok := a.V.(bool); ok {
		if y, ok := b.V.(bool); ok {
			return tri(x == y)
		}
	}
	if x, ok := a.V.(float64); ok {
		if y, ok := b.V.(float64); ok {
			return tri(x == y)
		}
	}
	return Unknown
}

func truthy(v Value) bool {
	switch x := v.V.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return v.Other || x != ""
	}
	return true
}

func tri(b bool) Tri {
	if b {
		return True
	}
	return False
}

func not(t Tri) Tri {
	switch t {
	case True:
		return False
	case False:
		return True
	}
	return Unknown
}

type token struct {
	kind string // op, str, num, ident
	text string
}

func lex(src string) ([]token, error) {
	var toks []token
	rs := []rune(src)
	for i := 0; i < len(rs); {
		c := rs[i]
		switch {
		case unicode.IsSpace(c):
			i++
		case c == '\'':
			var b strings.Builder
			i++
			for {
				if i >= len(rs) {
					return nil, fmt.Errorf("unterminated string")
				}
				if rs[i] == '\'' {
					if i+1 < len(rs) && rs[i+1] == '\'' {
						b.WriteRune('\'')
						i += 2
						continue
					}
					i++
					break
				}
				b.WriteRune(rs[i])
				i++
			}
			toks = append(toks, token{"str", b.String()})
		case i+1 < len(rs) && slices.Contains([]string{"&&", "||", "==", "!=", "<=", ">="}, string(rs[i:i+2])):
			toks = append(toks, token{"op", string(rs[i : i+2])})
			i += 2
		case strings.ContainsRune("!<>()[],.*", c):
			toks = append(toks, token{"op", string(c)})
			i++
		case unicode.IsDigit(c) || c == '-':
			j := i + 1
			for j < len(rs) && (unicode.IsDigit(rs[j]) || rs[j] == '.') {
				j++
			}
			toks = append(toks, token{"num", string(rs[i:j])})
			i = j
		case unicode.IsLetter(c) || c == '_':
			j := i + 1
			for j < len(rs) && (unicode.IsLetter(rs[j]) || unicode.IsDigit(rs[j]) || rs[j] == '_' || rs[j] == '-') {
				j++
			}
			toks = append(toks, token{"ident", string(rs[i:j])})
			i = j
		default:
			return nil, fmt.Errorf("unexpected %q", c)
		}
	}
	return toks, nil
}

type parser struct {
	toks []token
	pos  int
}

func (p *parser) peek() token {
	if p.pos < len(p.toks) {
		return p.toks[p.pos]
	}
	return token{}
}

func (p *parser) accept(op string) bool {
	if t := p.peek(); t.kind == "op" && t.text == op {
		p.pos++
		return true
	}
	return false
}

func (p *parser) expect(op string) error {
	if !p.accept(op) {
		return fmt.Errorf("expected %q", op)
	}
	return nil
}

// levels are the binary operators, loosest first.
var levels = [][]string{{"||"}, {"&&"}, {"==", "!="}, {"<=", ">=", "<", ">"}}

func (p *parser) binary(level int) (*node, error) {
	if level == len(levels) {
		return p.unary()
	}
	left, err := p.binary(level + 1)
	if err != nil {
		return nil, err
	}
	for {
		t := p.peek()
		if t.kind != "op" || !slices.Contains(levels[level], t.text) {
			return left, nil
		}
		p.pos++
		right, err := p.binary(level + 1)
		if err != nil {
			return nil, err
		}
		left = &node{op: t.text, args: []*node{left, right}}
	}
}

func (p *parser) unary() (*node, error) {
	if p.accept("!") {
		n, err := p.unary()
		return &node{op: "!", args: []*node{n}}, err
	}
	if p.accept("(") {
		n, err := p.binary(0)
		if err != nil {
			return nil, err
		}
		return n, p.expect(")")
	}
	t := p.peek()
	p.pos++
	switch t.kind {
	case "str":
		return &node{op: "lit", val: t.text}, nil
	case "num":
		f, err := strconv.ParseFloat(t.text, 64)
		return &node{op: "lit", val: f}, err
	case "ident":
		switch t.text {
		case "true", "false":
			return &node{op: "lit", val: t.text == "true"}, nil
		case "null":
			return &node{op: "lit"}, nil
		}
		if p.accept("(") {
			n, err := p.call(t.text)
			if next := p.peek(); err != nil || next.kind != "op" || next.text != "." && next.text != "[" {
				return n, err
			}
			// What a call's result holds is not followed, so it stays unknown.
			return p.path(t.text + "()")
		}
		return p.path(t.text)
	}
	return nil, fmt.Errorf("unexpected %q", t.text)
}

func (p *parser) call(name string) (*node, error) {
	n := &node{op: "call", name: name}
	if p.accept(")") {
		return n, nil
	}
	for {
		arg, err := p.binary(0)
		if err != nil {
			return nil, err
		}
		n.args = append(n.args, arg)
		if p.accept(",") {
			continue
		}
		return n, p.expect(")")
	}
}

func (p *parser) path(name string) (*node, error) {
	for {
		switch {
		case p.accept("."):
			t := p.peek()
			if t.kind != "ident" && t.text != "*" {
				return nil, fmt.Errorf("unexpected %q after %q", t.text, name)
			}
			p.pos++
			name += "." + t.text
		case p.accept("["):
			idx, err := p.binary(0)
			if err != nil {
				return nil, err
			}
			if err := p.expect("]"); err != nil {
				return nil, err
			}
			if s, ok := idx.val.(string); ok {
				name += "." + s
			} else {
				name += ".[]"
			}
		default:
			return &node{op: "path", name: name}, nil
		}
	}
}
