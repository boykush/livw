package cmd

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/boykush/livw/internal/config"
	"github.com/boykush/livw/internal/workflow"
	"github.com/spf13/cobra"
)

func init() { rootCmd.AddCommand(checkCmd) }

var checkCmd = &cobra.Command{
	Use:   "check",
	Short: "List what the workflows leave unsaid",
	Long: `Report every operation with no purpose written, every call about issues that
livw cannot read and no comment names, every comment that fits no call, and a
livw.yaml livw cannot read.

Whether a purpose is still true is for a reader to say.`,
	Args: cobra.NoArgs,
	RunE: func(*cobra.Command, []string) error {
		_, problems, err := workflow.Load(root)
		if err != nil {
			return err
		}
		for _, p := range problems {
			fmt.Println(p)
		}
		count := len(problems)
		if _, err := config.Load(filepath.Join(root, config.File)); err != nil {
			fmt.Println(err)
			var invalid *config.Invalid
			if errors.As(err, &invalid) {
				count += len(invalid.Problems)
			} else {
				count++
			}
		}
		if count > 0 {
			return fmt.Errorf("%d to fix", count)
		}
		return nil
	},
}
