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
}

// Load reads the declarations under root. Problems are entries to fix; an
// error is a file that cannot be read at all.
func Load(root string) (*Declarations, []workflow.Problem, error) {
	d := &Declarations{}
	data, err := os.ReadFile(filepath.Join(root, LabelsFile))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return d, nil, nil
	case err != nil:
		return nil, nil, err
	}
	d.HasLabels = true
	var problems []workflow.Problem
	d.Labels, problems = ParseLabels(filepath.ToSlash(LabelsFile), data)
	return d, problems, nil
}
