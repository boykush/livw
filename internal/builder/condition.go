package builder

import (
	"strings"

	"github.com/boykush/livw/internal/expr"
	"github.com/boykush/livw/internal/i18n"
)

// token is one piece of a condition on the page: a property, a value, or a
// word between them. Code keeps what livw has no words for.
type token struct{ Kind, Text, Path string }

// condition is an `if:` as written, and the tests in it: each group of tokens
// stays together on a line.
type condition struct {
	Raw    string
	Groups [][]token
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
// built from several expressions, has no groups and is shown as written.
func (r *renderer) condition(src string) *condition {
	if src == "" {
		return nil
	}
	c := &condition{Raw: src}
	e, err := expr.Parse(src)
	if err != nil {
		return c
	}
	word := func(op expr.Op) token { return token{Kind: "op", Text: i18n.T(r.cfg.Lang, "op."+string(op))} }
	for _, t := range e.Terms() {
		switch t.Op {
		case expr.And, expr.Or, expr.Not:
			w := word(t.Op)
			w.Kind = "join"
			c.Groups = append(c.Groups, []token{w})
		case expr.Open, expr.Close:
			c.Groups = append(c.Groups, []token{{Kind: "join", Text: string(t.Op)}})
		case expr.Code:
			c.Groups = append(c.Groups, []token{{Kind: "code", Text: t.Code}})
		default:
			group := []token{r.operand(t.Left), word(t.Op)}
			for _, o := range t.Right {
				group = append(group, r.operand(o))
			}
			c.Groups = append(c.Groups, group)
		}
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
