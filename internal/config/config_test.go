package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func load(t *testing.T, yaml string) error {
	t.Helper()
	path := filepath.Join(t.TempDir(), File)
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path)
	return err
}

func TestStatus(t *testing.T) {
	ok := `status:
  issue:
    - name: Backlog
    - name: In progress
      facts: [in-progress]
  project:
    - name: Todo
    - name: Implementing
      facts: [in-progress]
`
	if err := load(t, ok); err != nil {
		t.Fatal(err)
	}
	for yaml, want := range map[string]string{
		"status:\n  issue:\n    - name: A\n      fact: [a]\n":                                   "field fact not found",
		"status:\n  board: []\n":                                                                "field board not found",
		"status:\n  issue:\n    - name: A\n      facts: [a]\n    - name: B\n":                   `"B" has no facts`,
		"status:\n  project:\n    - name: A\n    - name: A\n      facts: [a]\n":                 `"A" is named twice`,
		"status:\n  issue:\n    - name: A\n      facts: [a]\n    - name: B\n      facts: [A]\n": `fact "A" already implies "A"`,
		"status:\n  issue:\n    - facts: [a]\n":                                                 "has no name",
	} {
		if err := load(t, yaml); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", yaml, err)
		}
	}
}
