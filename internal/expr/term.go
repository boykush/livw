package expr

import (
	"fmt"
	"strings"
)

// Op is how the parts of a condition relate, without the syntax for it.
type Op string

const (
	And       Op = "and"
	Or        Op = "or"
	Not       Op = "not"
	Open      Op = "("
	Close     Op = ")"
	Is        Op = "is"
	IsNot     Op = "is-not"
	Any       Op = "any" // one of several values
	None      Op = "none"
	Has       Op = "has"
	HasNot    Op = "has-not"
	Starts    Op = "starts"
	StartsNot Op = "starts-not"
	Ends      Op = "ends"
	EndsNot   Op = "ends-not"
	Set       Op = "set"
	Unset     Op = "unset"
	Less      Op = "<"
	AtMost    Op = "<="
	More      Op = ">"
	AtLeast   Op = ">="
	In        Op = "in" // a part of a string written out
	InNot     Op = "in-not"
	Code      Op = "code" // a call livw has no words for, kept as written
	// The state of the job's steps before, tested with no property.
	Success   Op = "success"
	Failure   Op = "failure"
	Cancelled Op = "cancelled"
	Always    Op = "always"
)

// statuses are the functions that test how the steps before went.
var statuses = map[string]Op{"success": Success, "failure": Failure, "cancelled": Cancelled, "always": Always}

// Operand is a property by its path, or a value written out.
type Operand struct{ Path, Value string }

// Term is one step of a condition as a person reads it: a joining word, a
// bracket, or a test of what Left is against Right.
type Term struct {
	Op    Op
	Left  Operand
	Right []Operand
	Code  string
}

var opposite = map[Op]Op{
	Is: IsNot, IsNot: Is, Any: None, None: Any, Has: HasNot, HasNot: Has, Set: Unset, Unset: Set,
	Starts: StartsNot, StartsNot: Starts, Ends: EndsNot, EndsNot: Ends,
	Less: AtLeast, AtLeast: Less, More: AtMost, AtMost: More, In: InNot, InNot: In,
}

// mirrored is a comparison read from its other side.
var mirrored = map[Op]Op{Is: Is, IsNot: IsNot, Less: More, More: Less, AtMost: AtLeast, AtLeast: AtMost}

var comparisons = map[string]Op{"==": Is, "!=": IsNot, "<": Less, "<=": AtMost, ">": More, ">=": AtLeast}

var searches = map[string]Op{"contains": Has, "startsWith": Starts, "endsWith": Ends}

// Terms takes the condition apart in the order it is written.
func (e Expr) Terms() []Term {
	if e.root == nil {
		return nil
	}
	return terms(e.root)
}

func terms(n *node) []Term {
	switch n.op {
	case "&&", "||":
		join := map[string]Op{"&&": And, "||": Or}[n.op]
		var out []Term
		for i, a := range n.args {
			if i > 0 {
				out = append(out, Term{Op: join})
			}
			part := terms(a)
			// Brackets show the grouping wherever the joining word changes, since a
			// reader need not know that "and" binds tighter.
			if (a.op == "&&" || a.op == "||") && a.op != n.op {
				part = bracket(part)
			}
			out = append(out, part...)
		}
		return out
	case "!":
		part := terms(n.args[0])
		if len(part) == 1 {
			if op, ok := opposite[part[0].Op]; ok {
				part[0].Op = op
				return part
			}
			if part[0].Op == Code {
				part[0].Code = "!" + part[0].Code
				return part
			}
			return append([]Term{{Op: Not}}, part...)
		}
		return append([]Term{{Op: Not}}, bracket(part)...)
	case "path":
		return []Term{{Op: Set, Left: Operand{Path: n.name}}}
	case "call":
		return []Term{search(n)}
	case "lit":
		return []Term{{Op: Code, Code: n.String()}}
	}
	return []Term{compare(n)}
}

func bracket(in []Term) []Term {
	return append(append([]Term{{Op: Open}}, in...), Term{Op: Close})
}

func compare(n *node) Term {
	op, a, b := comparisons[n.op], n.args[0], n.args[1]
	if a.op == "lit" {
		op, a, b = mirrored[op], b, a
	}
	left, okl := operand(a)
	right, okr := operand(b)
	if !okl || !okr || left.Path == "" {
		return Term{Op: Code, Code: n.String()}
	}
	// Nothing equals an empty word but a property that is missing.
	if right == (Operand{}) && (op == Is || op == IsNot) {
		return Term{Op: map[Op]Op{Is: Unset, IsNot: Set}[op], Left: left}
	}
	return Term{Op: op, Left: left, Right: []Operand{right}}
}

func search(n *node) Term {
	code := Term{Op: Code, Code: n.String()}
	if op, ok := statuses[n.name]; ok && len(n.args) == 0 {
		return Term{Op: op}
	}
	op, ok := searches[n.name]
	if !ok || len(n.args) != 2 {
		return code
	}
	if list := joined(n); list != "" {
		right, ok := operand(n.args[1])
		if !ok || right.Path != "" {
			return code
		}
		return Term{Op: Has, Left: Operand{Path: list}, Right: []Operand{right}}
	}
	if list, ok := value(n.args[0], nil).V.([]any); ok && op == Has {
		left, ok := operand(n.args[1])
		if !ok || left.Path == "" {
			return code
		}
		t := Term{Op: Any, Left: left}
		for _, v := range list {
			t.Right = append(t.Right, Operand{Value: fmt.Sprint(v)})
		}
		return t
	}
	left, okl := operand(n.args[0])
	right, okr := operand(n.args[1])
	if !okl || !okr {
		return code
	}
	// A property looked for in a string written out, such as the activities
	// contains('opened,edited', github.event.action) accepts.
	if left.Path == "" && right.Path != "" && op == Has {
		return Term{Op: In, Left: right, Right: []Operand{left}}
	}
	if left.Path == "" {
		return code
	}
	return Term{Op: op, Left: left, Right: []Operand{right}}
}

func operand(n *node) (Operand, bool) {
	switch n.op {
	case "path":
		return Operand{Path: n.name}, true
	case "lit":
		if n.val == nil {
			return Operand{}, true
		}
		return Operand{Value: fmt.Sprint(n.val)}, true
	}
	return Operand{}, false
}

// String writes a node back as GitHub would read it.
func (n *node) String() string {
	var args []string
	for _, a := range n.args {
		args = append(args, a.String())
	}
	switch n.op {
	case "lit":
		switch v := n.val.(type) {
		case nil:
			return "null"
		case string:
			return "'" + strings.ReplaceAll(v, "'", "''") + "'"
		default:
			return fmt.Sprint(v)
		}
	case "path":
		return n.name
	case "call":
		return n.name + "(" + strings.Join(args, ", ") + ")"
	case "!":
		return "!" + args[0]
	}
	return "(" + strings.Join(args, " "+n.op+" ") + ")"
}
