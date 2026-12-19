package builder

import (
	"slices"
	"strings"

	"github.com/boykush/livw/internal/expr"
	"github.com/boykush/livw/internal/i18n"
)

// token is one segment of a test: a property, an operator or a value. Code
// keeps what livw has no words for.
type token struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
	Path string `json:"path,omitempty"`
}

// clause is a test in its segments, with the brackets that open before it and
// close after it, or the word that joins its neighbours.
type clause struct {
	Join   string  `json:"join,omitempty"`
	Before string  `json:"before,omitempty"`
	After  string  `json:"after,omitempty"`
	Test   []token `json:"test,omitempty"`
}

// condition is an `if:` as written, and the clauses in it.
type condition struct {
	Raw     string   `json:"raw"`
	Clauses []clause `json:"clauses,omitempty"`
}

// names says what the paths an `if:` often looks at are. Any other path shows
// as it is, which is at least never wrong.
var names = map[string]string{
	"github.event_name":                       "event",
	"github.ref":                              "ref",
	"github.actor":                            "actor",
	"github.triggering_actor":                 "actor",
	"github.repository":                       "repository",
	"github.event.action":                     "activity",
	"github.event.label.name":                 "event-label",
	"github.event.type.name":                  "event-type",
	"github.event.milestone.title":            "event-milestone",
	"github.event.assignee.login":             "event-assignee",
	"github.event.issue.labels.*.name":        "label",
	"github.event.issue.type.name":            "type",
	"github.event.issue.milestone.title":      "milestone",
	"github.event.issue.assignee.login":       "assignee",
	"github.event.issue.assignees.*.login":    "assignee",
	"github.event.issue.user.login":           "author",
	"github.event.issue.author_association":   "author-role",
	"github.event.issue.state":                "state",
	"github.event.issue.state_reason":         "reason",
	"github.event.issue.title":                "title",
	"github.event.issue.body":                 "body",
	"github.event.issue.number":               "number",
	"github.event.issue.pull_request":         "pull-request",
	"github.event.comment.body":               "comment",
	"github.event.comment.user.login":         "commenter",
	"github.event.comment.author_association": "commenter-role",
}

// condition puts an `if:` into words. One livw cannot parse, such as a string
// built from several expressions, has no clauses and is shown as written. The
// joining words and brackets stay those of a formula in every language.
func (r *renderer) condition(src string) *condition {
	if src == "" {
		return nil
	}
	c := &condition{Raw: src}
	e, err := expr.Parse(src)
	if err != nil {
		return c
	}
	before := ""
	for _, t := range e.Terms() {
		var test []token
		switch t.Op {
		case expr.And, expr.Or:
			c.Clauses = append(c.Clauses, clause{Join: string(t.Op)})
			continue
		case expr.Not:
			before += "not "
			continue
		case expr.Open:
			before += "("
			continue
		case expr.Close:
			c.Clauses[len(c.Clauses)-1].After += ")"
			continue
		case expr.Code:
			test = []token{{Kind: "code", Text: t.Code}}
		default:
			test = []token{r.operand(t.Left), {Kind: "op", Text: i18n.T(r.cfg.Lang, "op."+string(t.Op))}}
			for _, o := range t.Right {
				test = append(test, r.operand(o))
			}
		}
		c.Clauses = append(c.Clauses, clause{Before: before, Test: test})
		before = ""
	}
	return c
}

func (r *renderer) operand(o expr.Operand) token {
	if o.Path == "" {
		return token{Kind: "value", Text: o.Value}
	}
	if key, ok := names[o.Path]; ok {
		return token{Kind: "prop", Text: i18n.T(r.cfg.Lang, "prop."+key), Path: o.Path}
	}
	return token{Kind: "path", Text: strings.TrimPrefix(o.Path, "github.event."), Path: o.Path}
}

// drawn are the tests a picture shows already: the event is the state a line
// leaves, and so is the label or type the event was about.
var drawn = map[string]bool{"event": true, "activity": true, "event-label": true, "event-type": true}

// guard names what a job's condition tests, for the lifecycle, where the rule's
// page has it in full. A test livw has no words for is "…": the name still
// says there is one.
func (r *renderer) guard(srcs ...string) string {
	var out []string
	add := func(s string) {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	for _, src := range srcs {
		c := r.condition(src)
		if c != nil && len(c.Clauses) == 0 {
			add("…")
			continue
		}
		for _, cl := range c.clauses() {
			for i, t := range cl.Test {
				switch {
				case t.Kind == "code":
					add("…")
				case (t.Kind == "prop" || t.Kind == "path" && i == 0) && !r.elsewhere(t, cl.Test):
					add(t.Text)
				}
			}
		}
	}
	return strings.Join(out, i18n.T(r.cfg.Lang, "list.sep"))
}

func (c *condition) clauses() []clause {
	if c == nil {
		return nil
	}
	return c.Clauses
}

// elsewhere says a test is drawn as something other than a guard. A label that
// is no kind is a state of its own, with a line from it.
func (r *renderer) elsewhere(t token, test []token) bool {
	key := names[t.Path]
	if key != "label" {
		return drawn[key]
	}
	for _, v := range test {
		if v.Kind == "value" && slices.Contains(r.cfg.Kinds.Labels, v.Text) {
			return false
		}
	}
	return true
}
