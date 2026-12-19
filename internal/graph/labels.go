package graph

import (
	"slices"
	"strings"

	"github.com/boykush/livw/internal/catalog"
	"github.com/boykush/livw/internal/expr"
	"github.com/boykush/livw/internal/workflow"
)

// LabelUse is a place a workflow names a label.
type LabelUse struct {
	Label string
	File  string
	Line  int
}

const prLabelsPath = "github.event.pull_request.labels.*.name"

// Labels lists the labels the workflows name: the ones their calls add, take
// off or list issues by, the ones their conditions test for, and the ones
// their triggers start on. A label known only when the workflow runs, or a
// pattern of labels, is left out.
func Labels(flows []*workflow.Workflow) []LabelUse {
	var out []LabelUse
	add := func(label, file string, line int) {
		u := LabelUse{label, file, line}
		if label != "" && !strings.ContainsAny(label, "$*") && !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	fromCond := func(c expr.Expr, file string, line int) {
		for _, l := range c.Compared(labelPath) {
			add(l, file, line)
		}
		for _, path := range []string{labelsPath, prLabelsPath} {
			for _, l := range c.Asked(path) {
				add(l, file, line)
			}
		}
	}
	for _, w := range flows {
		for _, j := range w.Jobs {
			// The first is the job's own; the rest are those of the jobs it needs.
			if len(j.Conds) > 0 {
				fromCond(j.Conds[0], w.File, j.Line)
			}
			for _, s := range j.Steps {
				fromCond(s.Cond, w.File, s.Line)
				for _, a := range s.Actions {
					file := w.File
					if a.File != "" {
						file = a.File
					}
					for _, e := range a.Op.Effects {
						if e.Kind == catalog.Label || e.Kind == catalog.Unlabel || e.Kind == catalog.Read {
							add(e.Arg, file, a.Line)
						}
					}
				}
			}
		}
	}
	return out
}
