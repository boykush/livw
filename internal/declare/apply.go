package declare

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/boykush/livw/internal/github"
)

// Labeler is where labels are kept: a repository on GitHub.
type Labeler interface {
	Labels() ([]github.Label, error)
	CreateLabel(github.Label) error
	UpdateLabel(name string, l github.Label) error
}

// ApplyLabels makes the repository's labels match the declared ones, and says
// what it changes on w. A dry run says it and changes nothing.
func ApplyLabels(w io.Writer, gh Labeler, declared []Label, dryRun bool) (Plan, error) {
	got, err := gh.Labels()
	if err != nil {
		return Plan{}, err
	}
	existing := make([]Label, len(got))
	for i, l := range got {
		existing[i] = Label{Name: l.Name, Color: l.Color, Description: l.Description}
	}
	plan := Diff(declared, existing)
	verb := func(s string) string {
		if dryRun {
			return "would " + s
		}
		return s
	}
	for _, l := range plan.Create {
		_, _ = fmt.Fprintf(w, "%s %s (color %s, description %q)\n", verb("create"), l.Name, l.Color, l.Description)
		if !dryRun {
			if err := gh.CreateLabel(apiLabel(l)); err != nil {
				return plan, err
			}
		}
	}
	for _, u := range plan.Update {
		_, _ = fmt.Fprintf(w, "%s %s: %s\n", verb("update"), u.Name, strings.Join(u.Changes(), ", "))
		if !dryRun {
			if err := gh.UpdateLabel(u.Name, apiLabel(u.New)); err != nil {
				return plan, err
			}
		}
	}
	if plan.Empty() {
		_, _ = fmt.Fprintln(w, "every declared label is up to date")
	}
	for _, name := range plan.Undeclared {
		_, _ = fmt.Fprintf(w, "not declared, left as it is: %s\n", name)
	}
	return plan, nil
}

func apiLabel(l Label) github.Label {
	return github.Label{Name: l.Name, Color: l.Color, Description: l.Description}
}

// Projects is where Projects (v2) are kept.
type Projects interface {
	Project(owner string, number int) (*github.Project, error)
	SetOptions(fieldID string, options []github.Option) error
}

// ApplyProject gives each declared field of a Project its declared options,
// and says what it changes on w. A dry run says it and changes nothing.
func ApplyProject(w io.Writer, gh Projects, d Project, dryRun bool) error {
	got, err := gh.Project(d.Owner, d.Number)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(w, "Project %q (%s/%d) from %s:\n", got.Title, d.Owner, d.Number, d.File)
	verb := func(s string) string {
		if dryRun {
			return "would " + s
		}
		return s
	}
	for _, f := range d.Fields {
		i := slices.IndexFunc(got.Fields, func(g github.SelectField) bool { return g.Name == f.Name })
		if i < 0 {
			return fmt.Errorf("%s:%d: Project %s/%d has no single-select field %q", d.File, f.Line, d.Owner, d.Number, f.Name)
		}
		field := got.Fields[i]
		plan := PlanOptions(f, field.Options)
		for _, c := range plan.Create {
			_, _ = fmt.Fprintf(w, "  %s: %s option %s\n", f.Name, verb("create"), c)
		}
		for _, u := range plan.Update {
			_, _ = fmt.Fprintf(w, "  %s: %s option %s\n", f.Name, verb("update"), u)
		}
		if o := plan.Order; o[0] != nil {
			_, _ = fmt.Fprintf(w, "  %s: %s the order %s → %s\n", f.Name, verb("change"), strings.Join(o[0], ", "), strings.Join(o[1], ", "))
		}
		for _, r := range plan.Remove {
			_, _ = fmt.Fprintf(w, "  %s: %s option %s, and the value of every item set to it\n", f.Name, verb("remove"), r)
		}
		if plan.Empty() {
			_, _ = fmt.Fprintf(w, "  %s: every declared option is up to date\n", f.Name)
		}
		for _, u := range plan.Undeclared {
			_, _ = fmt.Fprintf(w, "  %s: not declared, kept after the declared options: %s\n", f.Name, u)
		}
		if !dryRun && !plan.Empty() {
			if err := gh.SetOptions(field.ID, plan.Want); err != nil {
				return err
			}
		}
	}
	return nil
}
