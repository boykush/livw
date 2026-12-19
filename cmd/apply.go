package cmd

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/boykush/livw/internal/declare"
	"github.com/boykush/livw/internal/github"
	"github.com/spf13/cobra"
)

var (
	dryRun bool
	only   string
)

func init() {
	applyCmd.Flags().BoolVar(&dryRun, "dry-run", false, "print the changes without making them")
	applyCmd.Flags().StringVar(&only, "only", "", "apply one kind of resource, labels or projects, as each may need its own token")
	rootCmd.AddCommand(applyCmd)
}

var applyCmd = &cobra.Command{
	Use:   "apply",
	Short: "Create on GitHub what .github/livw declares",
	Long: `Create on GitHub the resources the workflows rely on, as the files under
.github/livw declare them, and bring the declared ones up to date. A resource on
GitHub that is not declared is listed and left as it is: apply deletes only
what a declaration says to remove.

  .github/livw/labels.yaml                     labels: name, color, description
  .github/livw/projects/<name>/project.yaml    a Project's single-select
                                               fields, such as Status: their
                                               options, in order
  .github/livw/projects/<name>/views/<view>/view.yaml
                                               a view of it, found by its
                                               number: name, layout, filter.
                                               apply never creates one

An option of a Project keeps its id, so the items set to it keep their value.
One on GitHub and not declared is kept after the declared ones, unless the
field lists it under remove.

The token comes from GH_TOKEN or GITHUB_TOKEN; for labels a workflow needs
issues: write. GITHUB_TOKEN reaches no Project, so a workflow applies labels and
Projects in two runs, --only labels and --only projects, each with its own
token. Without --only, a Project the token cannot reach is skipped; with
--only projects, it fails. The repository comes from GITHUB_REPOSITORY, or else
the git remote origin.`,
	Args: cobra.NoArgs,
	RunE: func(*cobra.Command, []string) error {
		labels, projects, err := kinds(only)
		if err != nil {
			return err
		}
		d, problems, err := declare.Load(root)
		if err != nil {
			return err
		}
		for _, p := range problems {
			fmt.Println(p)
		}
		if len(problems) > 0 {
			return fmt.Errorf("%d to fix in the declarations", len(problems))
		}
		labels = labels && d.HasLabels
		projects = projects && len(d.Projects) > 0
		if !labels && !projects {
			fmt.Printf("nothing to apply: %s declares no %s\n", filepath.ToSlash(declare.Dir), cmp.Or(only, "resources"))
			return nil
		}
		gh, err := github.FromEnv(root)
		if err != nil {
			return err
		}
		if gh.Token == "" && !dryRun {
			return errors.New("set GH_TOKEN or GITHUB_TOKEN to a token that can change the declared resources")
		}
		if labels {
			fmt.Printf("labels of %s:\n", gh.Repo)
			if _, err := declare.ApplyLabels(os.Stdout, gh, d.Labels, dryRun); err != nil {
				return err
			}
		}
		if !projects {
			return nil
		}
		for _, p := range d.Projects {
			reason := "there is no token to read it with"
			if gh.Token != "" {
				err := declare.ApplyProject(os.Stdout, gh, p, dryRun)
				if !errors.Is(err, github.ErrUnreachable) {
					if err != nil {
						return err
					}
					continue
				}
				reason = err.Error()
			}
			// Asked for by name, a Project out of reach is a failure, not a skip.
			if only == onlyProjects {
				return fmt.Errorf("--only projects: Project %s/%d from %s: %s", p.Owner, p.Number, p.File, reason)
			}
			fmt.Printf("Project %s/%d from %s: skipped, %s\n", p.Owner, p.Number, p.File, reason)
			fmt.Println("  apply Projects with a token that reaches them: livw apply --only projects")
		}
		return nil
	},
}

const (
	onlyLabels   = "labels"
	onlyProjects = "projects"
)

// kinds says which kinds of resource to apply for --only; empty is all.
func kinds(only string) (labels, projects bool, err error) {
	switch only {
	case "":
		return true, true, nil
	case onlyLabels:
		return true, false, nil
	case onlyProjects:
		return false, true, nil
	}
	return false, false, fmt.Errorf("--only %q: give labels or projects", only)
}
