package cmd

import (
	"fmt"

	"github.com/boykush/livw/internal/workflow"
	"github.com/spf13/cobra"
)

func init() { rootCmd.AddCommand(checkCmd) }

var checkCmd = &cobra.Command{
	Use:   "check",
	Short: "Check the annotations against the scripts they sit in",
	Long: `Report every annotation livw cannot read, every gh issue command a script runs
with no annotation, and every annotation naming one its script does not run.

Whether the purpose written in a comment is still true is for a reader to say.`,
	Args: cobra.NoArgs,
	RunE: func(*cobra.Command, []string) error {
		_, problems, err := workflow.Load(root)
		if err != nil {
			return err
		}
		for _, p := range problems {
			fmt.Println(p)
		}
		if len(problems) > 0 {
			return fmt.Errorf("%d to fix", len(problems))
		}
		return nil
	},
}
