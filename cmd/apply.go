package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/boykush/livw/internal/declare"
	"github.com/boykush/livw/internal/github"
	"github.com/spf13/cobra"
)

var dryRun bool

func init() {
	applyCmd.Flags().BoolVar(&dryRun, "dry-run", false, "print the changes without making them")
	rootCmd.AddCommand(applyCmd)
}

var applyCmd = &cobra.Command{
	Use:   "apply",
	Short: "Create on GitHub what .github/livw declares",
	Long: `Create the labels declared in .github/livw/labels.yaml, and set the color and
description of each to what it declares. A label on GitHub that is not declared
is listed and left as it is: apply never deletes.

The token comes from GH_TOKEN or GITHUB_TOKEN; a workflow needs issues: write.
The repository comes from GITHUB_REPOSITORY, or else the git remote origin.`,
	Args: cobra.NoArgs,
	RunE: func(*cobra.Command, []string) error {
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
		if !d.HasLabels {
			fmt.Printf("nothing to apply: there is no %s\n", filepath.ToSlash(declare.LabelsFile))
			return nil
		}
		gh, err := github.FromEnv(root)
		if err != nil {
			return err
		}
		if gh.Token == "" && !dryRun {
			return errors.New("set GH_TOKEN or GITHUB_TOKEN to a token that can write issues")
		}
		fmt.Printf("labels of %s:\n", gh.Repo)
		_, err = declare.ApplyLabels(os.Stdout, gh, d.Labels, dryRun)
		return err
	},
}
