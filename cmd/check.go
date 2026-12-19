package cmd

import (
	"fmt"
	"path/filepath"

	"github.com/boykush/livw/internal/declare"
	"github.com/boykush/livw/internal/graph"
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

Where .github/livw/labels.yaml exists, also report its malformed entries and
every label the workflows use that it does not declare. A declared label no
workflow uses is a note, not a failure. Report the malformed entries of every
Project declared under .github/livw/projects as well, and every value a view's
filter gives a declared field or a label that is not declared. Whether a
declared view exists on GitHub is for livw apply to say.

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
		d, found, err := declare.Load(root)
		if err != nil {
			return err
		}
		problems = append(problems, found...)
		var notes []string
		if d.HasLabels {
			missing, unused := checkLabels(flows, d.Labels)
			problems = append(problems, missing...)
			notes = unused
		}
		for _, p := range d.Projects {
			for _, v := range p.Views {
				var labels []declare.Label
				if d.HasLabels {
					labels = append([]declare.Label{}, d.Labels...)
				}
				problems = append(problems, declare.CheckFilter(p, v, labels)...)
			}
		}
		for _, p := range problems {
			fmt.Println(p)
		}
		for _, n := range notes {
			fmt.Println(n)
		}
		if len(problems) > 0 {
			return fmt.Errorf("%d to fix", len(problems))
		}
		return nil
	},
}

// checkLabels compares the labels the workflows use with the declared ones.
func checkLabels(flows []*workflow.Workflow, declared []declare.Label) (missing []workflow.Problem, unused []string) {
	file := filepath.ToSlash(declare.LabelsFile)
	uses := graph.Labels(flows)
	for _, u := range uses {
		if _, ok := declare.Find(declared, u.Label); !ok {
			missing = append(missing, workflow.Problem{File: u.File, Line: u.Line,
				Message: fmt.Sprintf("label %q is not declared in %s", u.Label, file)})
		}
	}
	for _, l := range declared {
		used := false
		for _, u := range uses {
			if _, ok := declare.Find([]declare.Label{l}, u.Label); ok {
				used = true
				break
			}
		}
		if !used {
			unused = append(unused, fmt.Sprintf("%s:%d: note: no workflow uses label %q", file, l.Line, l.Name))
		}
	}
	return missing, unused
}
