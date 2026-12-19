package builder

import (
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/boykush/livw/internal/catalog"
	"github.com/boykush/livw/internal/codeowners"
	"github.com/boykush/livw/internal/declare"
	"github.com/boykush/livw/internal/graph"
	"github.com/boykush/livw/internal/i18n"
	"github.com/boykush/livw/internal/workflow"
)

// owner is one owner as CODEOWNERS writes it, with its page where the text says it.
type owner struct{ Text, Href string }

// owned is something a rule relies on that has owners of its own: a file it
// is declared in.
type owned struct {
	Text, File, Href string
	Owners           []owner
}

func (r *renderer) ownersOf(file string) []owner {
	var out []owner
	for _, o := range r.owners.Owners(file) {
		out = append(out, owner{o, codeowners.Link(o)})
	}
	return out
}

// relies lists the declarations a rule uses that have owners: the labels file
// when it names a declared label, and the Projects it changes. A declaration
// no CODEOWNERS line covers says nothing, so it is left out.
func (r *renderer) relies(n *graph.Node) []owned {
	if r.owners == nil || r.decl == nil {
		return nil
	}
	var out []owned
	add := func(text, file string) {
		if o := r.ownersOf(file); len(o) > 0 {
			out = append(out, owned{text, path.Base(file), r.source.file(file), o})
		}
	}
	if r.decl.HasLabels && r.usesDeclaredLabel(n) {
		add(i18n.T(r.cfg.Lang, "owns.labels"), filepath.ToSlash(declare.LabelsFile))
	}
	for _, p := range r.projectsOf(n) {
		add(i18n.T(r.cfg.Lang, "owns.project", path.Base(path.Dir(p.File))), p.File)
	}
	return out
}

func (r *renderer) usesDeclaredLabel(n *graph.Node) bool {
	alone := *n.Flow
	alone.Jobs = []*workflow.Job{n.Job}
	for _, u := range graph.Labels([]*workflow.Workflow{&alone}) {
		if _, ok := declare.Find(r.decl.Labels, u.Label); ok {
			return true
		}
	}
	return false
}

// projectsOf gives the declared Projects a rule changes. A call names its
// Project by number, title or URL, so one declared alone is taken to be it.
func (r *renderer) projectsOf(n *graph.Node) []declare.Project {
	var args []string
	changes := false
	for _, s := range n.Job.Steps {
		for _, a := range s.Actions {
			for _, e := range a.Op.Effects {
				if e.Kind == catalog.Project {
					changes = true
					args = append(args, strings.ToLower(e.Arg))
				}
			}
		}
	}
	if !changes {
		return nil
	}
	var out []declare.Project
	for _, p := range r.decl.Projects {
		name := strings.ToLower(path.Base(path.Dir(p.File)))
		num := strconv.Itoa(p.Number)
		if slices.ContainsFunc(args, func(a string) bool {
			return a == name || a == num || strings.HasSuffix(a, "/projects/"+num)
		}) {
			out = append(out, p)
		}
	}
	if len(out) == 0 && len(r.decl.Projects) == 1 {
		out = r.decl.Projects
	}
	return out
}
