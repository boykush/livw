// Package config reads livw.yaml, the optional settings beside .github/.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"time"
	// A zone is found by name where the machine keeps no list of them.
	_ "time/tzdata"

	"github.com/boykush/livw/internal/i18n"
	"gopkg.in/yaml.v3"
)

// File is the config's name at the root of the documented repository.
const File = "livw.yaml"

// Config is what a repository may say about its own site.
type Config struct {
	Lang  i18n.Lang `yaml:"lang"`
	Title string    `yaml:"title"`
	Kinds Kinds     `yaml:"kinds"`
	// Status says which labels put an issue in each status.
	Status Status `yaml:"status"`
	// Timezone names the zone a schedule's times are shown in, as in
	// Asia/Tokyo. GitHub runs a cron in UTC, which is what an empty one shows.
	Timezone string `yaml:"timezone"`
	// Zone is Timezone looked up, and nil for UTC.
	Zone *time.Location `yaml:"-"`
}

// Kinds says what tells one sort of issue from another. The labels exclude each
// other, so a bug's lifecycle leaves out what only a feature goes through; any
// label not listed is taken as a state an issue of every kind can be in.
type Kinds struct {
	Labels []string `yaml:"labels"`
	Types  []string `yaml:"types"`
}

// Status lists the values of Issue Status and of a project's Status field,
// each in order, with the labels that imply it.
type Status struct {
	Issue   []State `yaml:"issue"`
	Project []State `yaml:"project"`
}

// State is one status value. A later one wins when an issue carries facts of
// several; one with no facts is where an issue with none of them is.
type State struct {
	Name  string   `yaml:"name"`
	Facts []string `yaml:"facts"`
}

// Lists names each declared list, in the order the site offers them.
func (s Status) Lists() []string {
	var out []string
	if len(s.Issue) > 0 {
		out = append(out, "issue")
	}
	if len(s.Project) > 0 {
		out = append(out, "project")
	}
	return out
}

// List is the states of a list Lists names.
func (s Status) List(name string) []State {
	if name == "issue" {
		return s.Issue
	}
	return s.Project
}

// Problems lists what keeps the declaration from saying one status for every
// set of labels.
func (s Status) Problems() []string {
	var out []string
	for _, list := range []string{"issue", "project"} {
		names, facts := map[string]bool{}, map[string]string{}
		for i, st := range s.List(list) {
			at := fmt.Sprintf("status.%s[%d]", list, i)
			switch {
			case st.Name == "":
				out = append(out, at+": has no name")
			case names[st.Name]:
				out = append(out, fmt.Sprintf("%s: %q is named twice", at, st.Name))
			}
			names[st.Name] = true
			if len(st.Facts) == 0 && i > 0 {
				out = append(out, fmt.Sprintf("%s: %q has no facts, which only the first may lack", at, st.Name))
			}
			for _, f := range st.Facts {
				if other, ok := facts[strings.ToLower(f)]; ok {
					out = append(out, fmt.Sprintf("%s: fact %q already implies %q", at, f, other))
				}
				facts[strings.ToLower(f)] = st.Name
			}
		}
	}
	return out
}

// Invalid is a config that parses but says something livw cannot use.
type Invalid struct {
	Path     string
	Problems []string
}

func (e *Invalid) Error() string {
	return e.Path + ":\n  " + strings.Join(e.Problems, "\n  ")
}

// Load reads the config at path. A missing file is every default.
func Load(path string) (Config, error) {
	cfg := Config{Lang: i18n.Default}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
		return cfg, fmt.Errorf("%s: %w", path, err)
	}
	if !i18n.Supported(cfg.Lang) {
		return cfg, fmt.Errorf("%s: lang %q is not one of %s", path, cfg.Lang, i18n.List())
	}
	if problems := cfg.Status.Problems(); len(problems) > 0 {
		return cfg, &Invalid{path, problems}
	}
	if cfg.Timezone != "" {
		if cfg.Zone, err = time.LoadLocation(cfg.Timezone); err != nil {
			return cfg, fmt.Errorf("%s: timezone %q is not a zone name such as Asia/Tokyo", path, cfg.Timezone)
		}
	}
	return cfg, nil
}
