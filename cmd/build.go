package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

func init() {
	buildCmd.Flags().StringVarP(&outDir, "out", "o", "dist", "output directory")
	rootCmd.AddCommand(buildCmd)
}

var buildCmd = &cobra.Command{
	Use:   "build",
	Short: "Build the site from .github/workflows",
	Long: `Build the workflows that start on an issue, or change one, as a static site.
Only those with a line "# livw: enabled" above their name: key are read. An
agentic workflow (gh-aw) is read from its .md, the line inside the frontmatter,
and what its agent may do from the safe outputs there.

An optional livw.yaml at the repository's root sets lang (en or ja), title,
kinds: the labels and issue types that tell one sort of issue from another, and
timezone: the zone a schedule's times are shown in, such as Asia/Tokyo. A cron
runs in UTC, which is what the site shows without one, and for a zone that
changes its clocks. default-branch names the branch pull requests merge into,
main when left out: a push to it alone is read as a pull request's merge.`,
	Args: cobra.NoArgs,
	RunE: func(*cobra.Command, []string) error {
		fmt.Printf("Building to %s/\n", outDir)
		return newBuilder().Build()
	},
}
