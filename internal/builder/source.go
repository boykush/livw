package builder

import (
	"os/exec"
	"regexp"
	"strings"

	"github.com/caarlos0/env/v11"
)

// environment is what the site reads of a workflow run's environment.
type environment struct {
	Repo string `env:"GITHUB_REPOSITORY"`
}

// source is where a workflow file can be read on GitHub. Zero when the
// repository's remote does not say, and then the site links to no file.
type source struct{ Repo, base string }

var remote = regexp.MustCompile(`github\.com[:/]([^/]+/[^/]+?)(?:\.git)?/?$`)

func sourceOf(root string) (source, error) {
	e, err := env.ParseAs[environment]()
	if err != nil {
		return source{}, err
	}
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", root}, args...)...).Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	repo := e.Repo
	if m := remote.FindStringSubmatch(git("remote", "get-url", "origin")); repo == "" && m != nil {
		repo = m[1]
	}
	rev := git("rev-parse", "HEAD")
	if repo == "" || rev == "" {
		return source{}, nil
	}
	return source{repo, "https://github.com/" + repo + "/blob/" + rev + "/" + git("rev-parse", "--show-prefix")}, nil
}

// file links to a file. GitHub renders Markdown, and numbers its lines only
// when asked for the text.
func (s source) file(path string) string {
	if s.base == "" {
		return ""
	}
	if strings.HasSuffix(path, ".md") {
		return s.base + path + "?plain=1"
	}
	return s.base + path
}
