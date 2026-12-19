package cmd

import (
	"fmt"

	"github.com/boykush/livw/internal/workflow"
	"github.com/spf13/cobra"
)

func init() { rootCmd.AddCommand(checkCmd) }

var checkCmd = &cobra.Command{
	Use:   "check",
	Short: "List what the workflows leave unsaid",
	Long: `Read the workflows with a line "# livw: enabled" above their name: key.

Report every operation with no purpose written, every call about issues that
livw cannot read and no comment names, and every comment that fits no call.

Whether a purpose is still true is for a reader to say.`,
	Args: cobra.NoArgs,
	RunE: func(*cobra.Command, []string) error {
		flows, problems, err := workflow.Load(root)
		if err != nil {
			return err
		}
		if len(flows) == 0 {
			fmt.Printf("No workflow is enabled for livw: add a line %q above a workflow's name: to read it\n", workflow.Enabled)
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
