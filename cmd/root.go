package cmd

import (
	"github.com/boykush/livw/internal/builder"
	"github.com/spf13/cobra"
)

var root, outDir string

var rootCmd = &cobra.Command{
	Use:   "livw",
	Short: "Living Workflow - A living Definition of Workflow, read from your GitHub Actions.",
	Long: `Living Workflow - A living Definition of Workflow, read from your GitHub Actions.

livw reads what a script does from the gh issue, gh project and gh api calls
in it. A comment right above a call says what it is for:

  # livw: Every new issue waits here until someone has read it.
  gh issue edit "$NUMBER" --add-label triage

Where livw cannot read the call, such as JavaScript, GraphQL or an action with
no script, the comment names the operation as well:

  // livw[gh issue edit --add-label triage]: Every new issue waits here.

An operation is named as gh issue …, gh project …, gh api …, or graphql
<mutation>.`,
	SilenceUsage: true,
}

func init() {
	rootCmd.PersistentFlags().StringVarP(&root, "dir", "C", ".", "root of the repository whose workflows to read")
}

func newBuilder() *builder.Builder { return &builder.Builder{Root: root, OutDir: outDir} }

// Execute runs the command line.
func Execute() error { return rootCmd.Execute() }
