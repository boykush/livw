package cmd

import (
	"fmt"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/boykush/livw/internal/catalog"
	"github.com/boykush/livw/internal/codeowners"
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
Project declared under .github/livw/projects as well, and every use of the
set-status action that names a Project not declared there or a Status that is
not one of its options.

Where a CODEOWNERS file exists, note every line GitHub skips and every
pattern that matches no file.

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
		problems = append(problems, checkStatuses(flows, d.Projects)...)
		var notes []string
		if d.HasLabels {
			missing, unused := checkLabels(flows, d.Labels)
			problems = append(problems, missing...)
			notes = unused
		}
		owners, err := codeowners.Load(root)
		if err != nil {
			return err
		}
		if owners != nil {
			notes = append(notes, checkOwners(owners, files(root))...)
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

// checkOwners notes the CODEOWNERS lines that give no file an owner: those
// GitHub skips, and those whose pattern matches none of files.
func checkOwners(f *codeowners.File, files []string) []string {
	var out []string
	for _, s := range f.Skipped {
		out = append(out, fmt.Sprintf("%s:%d: note: GitHub skips this line: %s", f.Path, s.Line, s.Reason))
	}
	for _, r := range f.Rules {
		matched := false
		for _, file := range files {
			if r.Matches(file) {
				matched = true
				break
			}
		}
		if !matched {
			out = append(out, fmt.Sprintf("%s:%d: note: pattern %q matches no file", f.Path, r.Line, r.Pattern))
		}
	}
	return out
}

// files lists the repository's files from root: those git tracks or would,
// or without git every file but its own.
func files(root string) []string {
	out, err := exec.Command("git", "-C", root, "ls-files", "--cached", "--others", "--exclude-standard").Output()
	if err == nil {
		return strings.Fields(string(out))
	}
	var all []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(root, p)
			all = append(all, filepath.ToSlash(rel))
		}
		return nil
	})
	return all
}

// checkStatuses compares what the set-status action is given with the
// declared Projects. A value known only when the workflow runs cannot be.
func checkStatuses(flows []*workflow.Workflow, projects []declare.Project) []workflow.Problem {
	var out []workflow.Problem
	for _, w := range flows {
		for _, j := range w.Jobs {
			for _, s := range j.Steps {
				for _, a := range s.Actions {
					if a.Op.Name != catalog.SetStatus {
						continue
					}
					file := w.File
					if a.File != "" {
						file = a.File
					}
					if msg := statusProblem(a, projects); msg != "" {
						out = append(out, workflow.Problem{File: file, Line: a.Line, Message: msg})
					}
				}
			}
		}
	}
	return out
}

func statusProblem(a workflow.Action, projects []declare.Project) string {
	status := a.Op.Effects[0].Arg
	if strings.Contains(a.Project+status, "$") {
		return fmt.Sprintf("project %q and status %q are to be written out, as livw checks them against the declarations", a.Project, status)
	}
	p, ok := declare.FindProject(projects, a.Project)
	if !ok {
		return fmt.Sprintf("Project %q is not declared: there is no %s", a.Project, filepath.ToSlash(filepath.Join(declare.ProjectsDir, a.Project, declare.ProjectFile)))
	}
	f, ok := p.Status()
	if !ok {
		return fmt.Sprintf("Project %q declares no %s field in %s", a.Project, declare.StatusField, p.File)
	}
	if _, ok := f.Option(status); !ok {
		var names []string
		for _, o := range f.Options {
			names = append(names, o.Name)
		}
		return fmt.Sprintf("Status %q is not an option of Project %q: %s declares %s", status, a.Project, p.File, strings.Join(names, ", "))
	}
	return ""
}
