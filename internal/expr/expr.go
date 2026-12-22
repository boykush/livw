// Package expr reads the `if:` conditions of GitHub Actions well enough to say
// whether one can hold for a given event. Most of what a condition looks at is
// only known when it runs, so the answer has three values: an unknown is never
// taken for a no.
package expr

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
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
	if strings.HasPrefix(src, "${{") && strings.HasSuffix(src, "}}") {
		// One ${{ }} round it all, unless what is inside is closed early:
		// ${{ a }} && ${{ b }}. A string may hold ${{ of its own.
		if inner := strings.TrimSpace(src[3 : len(src)-2]); strings.Count(src, "${{") == 1 || lexErr(inner) == nil {
			src = inner
		}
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
		if n.op != "call" || n.name != "contains" || len(n.args) != 2 || (n.args[0].op != "path" || n.args[0].name != path) && joined(n) != path {
			return
		}
		if s, ok := n.args[1].val.(string); ok && !slices.Contains(out, s) {
			out = append(out, s)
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
	case "<", "<=", ">", ">=":
		return order(n.op, value(n.args[0], env), value(n.args[1], env))
	case "call":
		if searches[n.name] != "" {
			return call(n, env)
		}
	}
	v := value(n, env)
	if !v.Known {
		return Unknown
	}
	return tri(truthy(v))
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
	// A list written out as one string holds the word wherever an item is
	// that word, and may where none is: another item may hold it.
	if list := joined(n); list != "" {
		if item, ok := value(n.args[1], env).V.(string); ok && env != nil && env.Has(list, item) == True {
			return True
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

// joined is the list a search looks through as one string, made with join()
// or toJSON(): contains(join(github.event.issue.labels.*.name, ','), 'ready').
func joined(n *node) string {
	if n.name != "contains" || len(n.args) != 2 {
		return ""
	}
	a := n.args[0]
	if a.op != "call" || a.name != "join" && a.name != "toJSON" || len(a.args) == 0 || len(a.args) > 2 {
		return ""
	}
	if a.args[0].op == "path" && strings.Contains(a.args[0].name, ".*") {
		return a.args[0].name
	}
	return ""
}

func value(n *node, env Env) Value {
	switch n.op {
	case "lit":
		return Value{Known: true, V: n.val}
	case "path":
		if env != nil {
			return env.Lookup(n.name)
		}
	case "&&", "||":
		// Each gives one of its sides, not a boolean: && the first that is
		// falsy, || the first that is truthy, or else the last.
		a := value(n.args[0], env)
		if !a.Known {
			return Value{}
		}
		if truthy(a) == (n.op == "&&") {
			return value(n.args[1], env)
		}
		return a
	case "call":
		switch n.name {
		case "fromJSON":
			if len(n.args) == 1 {
				if s, ok := value(n.args[0], env).V.(string); ok {
					var v any
					if json.Unmarshal([]byte(s), &v) == nil {
						return Value{Known: true, V: v}
					}
				}
			}
			return Value{}
		case "case":
			return choose(n, env)
		}
		if searches[n.name] == "" {
			return Value{}
		}
		fallthrough
	case "!", "==", "!=", "<", "<=", ">", ">=":
		if t := truth(n, env); t != Unknown {
			return Value{Known: true, V: t == True}
		}
	}
	return Value{}
}

// choose is what case() gives: the value after the first predicate that holds,
// or the last argument where none does.
func choose(n *node, env Env) Value {
	if len(n.args)%2 == 0 {
		return Value{}
	}
	for i := 0; i+1 < len(n.args); i += 2 {
		switch truth(n.args[i], env) {
		case True:
			return value(n.args[i+1], env)
		case Unknown:
			return Value{}
		}
	}
	return value(n.args[len(n.args)-1], env)
}

// equal compares the way GitHub does: strings ignore case, and values of
// different types are compared as numbers, save a list or an object, which
// equals nothing of another type. Two lists are equal only when they are one,
// which livw cannot tell.
func equal(a, b Value) Tri {
	if !a.Known || !b.Known {
		return Unknown
	}
	if a.Other || b.Other {
		return otherEqual(a, b)
	}
	if x, ok := a.V.(string); ok {
		if y, ok := b.V.(string); ok {
			return tri(strings.EqualFold(x, y))
		}
	}
	if x, ok := a.V.(bool); ok {
		if y, ok := b.V.(bool); ok {
			return tri(x == y)
		}
	}
	if a.V == nil && b.V == nil {
		return True
	}
	ca, cb := collection(a.V), collection(b.V)
	switch {
	case ca && cb:
		return Unknown
	case ca || cb:
		return False
	}
	x, y := number(a.V), number(b.V)
	return tri(x == y) // false for NaN
}

// otherEqual compares a string known to be none of those the condition names.
// It equals none of them; where the other side is no string, nothing is
// certain but that a missing property is no word.
func otherEqual(a, b Value) Tri {
	if !a.Other {
		a, b = b, a
	}
	switch b.V.(type) {
	case string, nil:
		return False
	}
	return Unknown
}

// order compares with <, <=, > or >=, as GitHub does: strings by their letters
// whatever their case, other values as numbers. NaN, and a list or an object,
// is neither less nor more than anything.
func order(op string, a, b Value) Tri {
	if !a.Known || !b.Known || a.Other || b.Other {
		return Unknown
	}
	eq := False
	if op == "<=" || op == ">=" {
		eq = equal(a, b)
		if eq == True {
			return True
		}
	}
	c, ok := sign(a.V, b.V)
	if !ok {
		return eq
	}
	switch op {
	case "<", "<=":
		return tri(c < 0)
	}
	return tri(c > 0)
}

// sign gives the sign of a against b, and false where neither is less.
func sign(a, b any) (int, bool) {
	if x, ok := a.(string); ok {
		if y, ok := b.(string); ok {
			// GitHub ignores case by comparing in upper case.
			return strings.Compare(strings.ToUpper(x), strings.ToUpper(y)), true
		}
	}
	if collection(a) || collection(b) {
		return 0, false
	}
	x, y := number(a), number(b)
	if math.IsNaN(x) || math.IsNaN(y) {
		return 0, false
	}
	switch {
	case x < y:
		return -1, true
	case x > y:
		return 1, true
	}
	return 0, true
}

func collection(v any) bool {
	switch v.(type) {
	case []any, map[string]any:
		return true
	}
	return false
}

// number is a value as GitHub takes it for a number: null is 0, a boolean 0 or
// 1, and a string what it says, 0 when empty and NaN when it says no number.
func number(v any) float64 {
	switch x := v.(type) {
	case nil:
		return 0
	case bool:
		if x {
			return 1
		}
		return 0
	case float64:
		return x
	case string:
		x = strings.TrimSpace(x)
		if x == "" {
			return 0
		}
		return parseNumber(x)
	}
	return math.NaN()
}

var decimal = regexp.MustCompile(`^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$`)

// parseNumber reads a number as GitHub writes one: decimal with an exponent or
// not, hexadecimal after 0x, octal after 0o, or Infinity. Anything else is NaN.
func parseNumber(s string) float64 {
	switch {
	case decimal.MatchString(s):
		f, err := strconv.ParseFloat(s, 64)
		if err == nil || errors.Is(err, strconv.ErrRange) {
			return f
		}
	case strings.HasPrefix(s, "0x") && len(s) > 2:
		if i, err := strconv.ParseInt(s[2:], 16, 32); err == nil && !strings.ContainsAny(s[2:], "+-_") {
			return float64(i)
		}
	case strings.HasPrefix(s, "0o") && len(s) > 2:
		if i, err := strconv.ParseInt(s[2:], 8, 32); err == nil && !strings.ContainsAny(s[2:], "+-_") {
			return float64(i)
		}
	case s == "Infinity":
		return math.Inf(1)
	case s == "-Infinity":
		return math.Inf(-1)
	}
	return math.NaN()
}

func truthy(v Value) bool {
	switch x := v.V.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0 && !math.IsNaN(x)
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

// errPartial is a condition with ${{ }} round a part of it. GitHub reads such
// an if: as text with the parts put in, and text that is not empty holds.
var errPartial = errors.New("${{ }} wraps only a part of the condition, so GitHub reads the whole as text, which always holds: wrap the whole condition in one ${{ }}, or leave ${{ }} out")

// functions are GitHub's functions by their names in lower case: GitHub reads
// a function's name whatever its case.
var functions = map[string]string{}

func init() {
	for _, name := range []string{
		"contains", "startsWith", "endsWith", "format", "join", "toJSON", "fromJSON", "hashFiles", "case",
		"success", "always", "cancelled", "failure",
	} {
		functions[strings.ToLower(name)] = name
	}
}

// fold writes a path the one way GitHub reads it, as it reads a context's name
// and the properties under it whatever their case. Under github, what the
// workflow names itself, its inputs and a dispatch's payload, keeps its case,
// as do the names under other contexts, to be shown as written.
func fold(path string) string {
	parts := strings.Split(path, ".")
	parts[0] = strings.ToLower(parts[0])
	if parts[0] == "github" {
		for i := 1; i < len(parts); i++ {
			parts[i] = strings.ToLower(parts[i])
			if parts[i] == "inputs" || parts[i] == "client_payload" {
				break
			}
		}
	}
	return strings.Join(parts, ".")
}

func lexErr(src string) error {
	_, err := lex(src)
	return err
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
		case c == '$' && strings.HasPrefix(string(rs[i:]), "${{"):
			return nil, errPartial
		case unicode.IsDigit(c) || c == '-' || c == '+':
			// A number runs to where a token could start, as GitHub reads one.
			j := i + 1
			for j < len(rs) && !unicode.IsSpace(rs[j]) && !strings.ContainsRune("()[],!=<>&|", rs[j]) {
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
		f := parseNumber(t.text)
		if math.IsNaN(f) {
			return nil, fmt.Errorf("unexpected %q", t.text)
		}
		return &node{op: "lit", val: f}, nil
	case "ident":
		// These words are GitHub's own, written in this case alone.
		switch t.text {
		case "true", "false":
			return &node{op: "lit", val: t.text == "true"}, nil
		case "null":
			return &node{op: "lit"}, nil
		case "NaN":
			return &node{op: "lit", val: math.NaN()}, nil
		case "Infinity":
			return &node{op: "lit", val: math.Inf(1)}, nil
		}
		if p.accept("(") {
			name := t.text
			if known, ok := functions[strings.ToLower(name)]; ok {
				name = known
			}
			n, err := p.call(name)
			if next := p.peek(); err != nil || next.kind != "op" || next.text != "." && next.text != "[" {
				return n, err
			}
			// What a call's result holds is not followed, so it stays unknown.
			return p.path(name + "()")
		}
		n, err := p.path(t.text)
		if err == nil {
			n.name = fold(n.name)
		}
		return n, err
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
