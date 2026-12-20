// Package config reads livw.yaml, the optional settings beside .github/.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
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
	// Timezone names the zone a schedule's times are shown in, as in
	// Asia/Tokyo. GitHub runs a cron in UTC, which is what an empty one shows.
	Timezone string `yaml:"timezone"`
	// DefaultBranch is the branch pull requests merge into, main unless said.
	// A push to it alone is read as a pull request's merge.
	DefaultBranch string `yaml:"default-branch"`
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

// Load reads the config at path. A missing file is every default.
func Load(path string) (Config, error) {
	cfg := Config{Lang: i18n.Default, DefaultBranch: "main"}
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
	if cfg.DefaultBranch == "" {
		return cfg, fmt.Errorf("%s: default-branch is empty: name the branch pull requests merge into, or leave it out for main", path)
	}
	if cfg.Timezone != "" {
		if cfg.Zone, err = time.LoadLocation(cfg.Timezone); err != nil {
			return cfg, fmt.Errorf("%s: timezone %q is not a zone name such as Asia/Tokyo", path, cfg.Timezone)
		}
	}
	return cfg, nil
}
