// Package declare reads what a repository declares its workflows rely on, such
// as the labels they add and test for. The workflows themselves are read, not
// declared; what they need from GitHub is kept beside them, one file for each
// kind of resource under .github/livw/, and livw creates it.
package declare

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/boykush/livw/internal/workflow"
)

// Dir holds the declarations, from the repository's root.
var Dir = filepath.Join(".github", "livw")

// LabelsFile is the declaration of the repository's labels.
var LabelsFile = filepath.Join(Dir, "labels.yaml")

// Declarations is every file under Dir. A file that is missing declares
// nothing, and livw leaves that kind of resource alone.
type Declarations struct {
	// Labels is nil when there is no labels file.
	Labels []Label
	// HasLabels says the labels file exists, even when it lists none.
	HasLabels bool
	// Projects has one entry for each file in ProjectsDir.
	Projects []Project
}

// Empty says nothing is declared.
func (d *Declarations) Empty() bool { return !d.HasLabels && len(d.Projects) == 0 }

// Load reads the declarations under root. Problems are entries to fix; an
// error is a file that cannot be read at all.
func Load(root string) (*Declarations, []workflow.Problem, error) {
	d := &Declarations{}
	var problems []workflow.Problem
	data, err := os.ReadFile(filepath.Join(root, LabelsFile))
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, nil, err
	default:
		d.HasLabels = true
		d.Labels, problems = ParseLabels(filepath.ToSlash(LabelsFile), data)
	}
	entries, err := os.ReadDir(filepath.Join(root, ProjectsDir))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		file := filepath.ToSlash(filepath.Join(ProjectsDir, e.Name()))
		if filepath.Ext(e.Name()) != ".yaml" {
			problems = append(problems, workflow.Problem{File: file, Line: 1, Message: "a Project is declared in a file named <name>.yaml"})
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			return nil, nil, err
		}
		p, found := ParseProject(file, data)
		problems = append(problems, found...)
		d.Projects = append(d.Projects, p)
	}
	return d, problems, nil
}
