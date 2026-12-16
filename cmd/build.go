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

An optional livw.yaml at the repository's root sets lang (en or ja), title, and
kinds: the labels and issue types that tell one sort of issue from another.`,
	Args: cobra.NoArgs,
	RunE: func(*cobra.Command, []string) error {
		fmt.Printf("Building to %s/\n", outDir)
		return newBuilder().Build()
	},
}
