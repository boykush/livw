// Package declare reads what a repository declares its workflows rely on, such
// as the labels they add and test for. The workflows themselves are read, not
// declared; what they need from GitHub is kept beside them, one file for each
// kind of resource under .github/livw/, and livw creates it.
package declare

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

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
	// Projects has one entry for each folder in ProjectsDir.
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
		dir := filepath.ToSlash(filepath.Join(ProjectsDir, e.Name()))
		if !e.IsDir() {
			// A file of its own here is likely a Project in the wrong place.
			if ext := filepath.Ext(e.Name()); ext == ".yaml" || ext == ".yml" {
				problems = append(problems, workflow.Problem{File: dir, Line: 1,
					Message: fmt.Sprintf("a Project is declared in a folder of its own, as %s/%s/%s", ProjectsDir, strings.TrimSuffix(e.Name(), ext), ProjectFile)})
			}
			continue
		}
		file := dir + "/" + ProjectFile
		data, err := os.ReadFile(filepath.Join(root, file))
		if errors.Is(err, fs.ErrNotExist) {
			problems = append(problems, workflow.Problem{File: dir, Line: 1, Message: fmt.Sprintf("the folder has no %s declaring its Project", ProjectFile)})
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		p, found := ParseProject(file, data)
		problems = append(problems, found...)
		views, found, err := loadViews(root, dir)
		if err != nil {
			return nil, nil, err
		}
		p.Views = views
		problems = append(problems, found...)
		d.Projects = append(d.Projects, p)
	}
	return d, problems, nil
}

// ViewFile is the name of a view's declaration in its folder.
const ViewFile = "view.yaml"

// loadViews reads the views declared in dir/views, one folder for each.
func loadViews(root, dir string) ([]View, []workflow.Problem, error) {
	entries, err := os.ReadDir(filepath.Join(root, dir, "views"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var views []View
	var problems []workflow.Problem
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		vdir := dir + "/views/" + e.Name()
		file := vdir + "/" + ViewFile
		data, err := os.ReadFile(filepath.Join(root, file))
		if errors.Is(err, fs.ErrNotExist) {
			problems = append(problems, workflow.Problem{File: vdir, Line: 1, Message: fmt.Sprintf("the folder has no %s declaring its view", ViewFile)})
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		v, found := ParseView(file, data)
		problems = append(problems, found...)
		if i := slices.IndexFunc(views, func(w View) bool { return w.Number == v.Number }); v.Number > 0 && i >= 0 {
			problems = append(problems, workflow.Problem{File: file, Line: 1, Message: fmt.Sprintf("view %d is declared again, first in %s", v.Number, views[i].File)})
			continue
		}
		views = append(views, v)
	}
	return views, problems, nil
}
