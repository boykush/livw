package cmd

import (
	"fmt"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/boykush/livw/internal/builder"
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
Project declared under .github/livw/projects as well, and every option a rule
sets (gh project item-edit --field … --value …, or an annotation
livw[graphql updateProjectV2ItemFieldValue project=… field=… option=…]) that
is not one its Project declares for that field. Where a Project declares
which Status an item moves to from which (from: on its options), also report
every rule that sets a Status on an issue coming from one it does not name.
from is optional: a Project may declare the transitions of a part of its
Status, and leave the rest for later.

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
		problems = append(problems, checkOptions(flows, d.Projects)...)
		strays, err := builder.Strays(root, flows, d)
		if err != nil {
			return err
		}
		problems = append(problems, strays...)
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

// checkOptions compares the option each annotation sets with the field its
// Project declares. A value known only when the workflow runs cannot be.
func checkOptions(flows []*workflow.Workflow, projects []declare.Project) []workflow.Problem {
	var out []workflow.Problem
	for _, w := range flows {
		for _, j := range w.Jobs {
			for _, s := range j.Steps {
				for _, a := range s.Actions {
					option := a.Op.Arg(catalog.Option)
					if option == "" {
						continue
					}
					file := w.File
					if a.File != "" {
						file = a.File
					}
					if msg := optionProblem(a.Op, option, projects); msg != "" {
						out = append(out, workflow.Problem{File: file, Line: a.Line, Message: msg})
					}
				}
			}
		}
	}
	return out
}

func optionProblem(op catalog.Operation, option string, projects []declare.Project) string {
	project, field := op.Arg(catalog.Project), op.Field
	if strings.Contains(op.Owner+project+field+option, "$") {
		return fmt.Sprintf("project %q, field %q and option %q are to be written out, as livw checks them against the declarations", project, field, option)
	}
	p, ok := declare.ProjectOf(projects, op)
	switch {
	case !ok && op.Owner != "":
		return fmt.Sprintf("Project %s of %s is not declared: no %s under %s says owner: %s, number: %s", project, op.Owner, declare.ProjectFile, filepath.ToSlash(declare.ProjectsDir), op.Owner, project)
	case !ok:
		return fmt.Sprintf("Project %q is not declared: there is no %s", project, filepath.ToSlash(filepath.Join(declare.ProjectsDir, project, declare.ProjectFile)))
	}
	project = p.Name
	f, ok := p.Field(field)
	if !ok {
		return fmt.Sprintf("Project %q declares no field %q in %s", project, field, p.File)
	}
	if _, ok := f.Option(option); !ok {
		var names []string
		for _, o := range f.Options {
			names = append(names, o.Name)
		}
		return fmt.Sprintf("%q is not an option of %s in Project %q: %s declares %s", option, field, project, p.File, strings.Join(names, ", "))
	}
	return ""
}
