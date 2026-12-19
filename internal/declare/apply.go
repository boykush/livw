package declare

import (
	"fmt"
	"io"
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
