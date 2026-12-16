package cmd

import (
	"github.com/boykush/livw/internal/builder"
	"github.com/spf13/cobra"
)

var root, outDir string

var rootCmd = &cobra.Command{
	Use:   "livw",
	Short: "Living Workflow - The rules your team works by, read from the workflows that carry them out.",
	Long: `Living Workflow - The rules your team works by, read from the workflows that carry them out.

A comment in a script names the GitHub operation it runs, and the lines below
it say what for:

  # livw: gh issue edit --add-label triage
  # Every new issue waits here until someone has read it.
  gh issue edit "$NUMBER" --add-label triage

In JavaScript the comment starts with //. livw reads three ways of writing an
operation: gh issue …, gh api …, and graphql <mutation>.`,
	SilenceUsage: true,
}

func init() {
	rootCmd.PersistentFlags().StringVarP(&root, "dir", "C", ".", "root of the repository whose workflows to read")
}

func newBuilder() *builder.Builder { return &builder.Builder{Root: root, OutDir: outDir} }

// Execute runs the command line.
func Execute() error { return rootCmd.Execute() }
