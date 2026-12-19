package codeowners

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The patterns are those of the example in GitHub's docs, "About code owners".
func TestMatchesGitHubExamples(t *testing.T) {
	cases := []struct {
		pattern string
		yes, no []string
	}{
		{"*", []string{"README.md", "a/b/c.go"}, nil},
		{"*.js", []string{"app.js", "src/deep/app.js"}, []string{"app.jsx", "app.ts"}},
		{"/build/logs/", []string{"build/logs/a.log", "build/logs/old/b.log"}, []string{"build/logs", "x/build/logs/a.log"}},
		{"docs/*", []string{"docs/getting-started.md"}, []string{"docs/build-app/troubleshooting.md", "x/docs/a.md"}},
		{"apps/", []string{"apps/a.go", "x/apps/b/c.go"}, []string{"apps", "myapps/a.go"}},
		{"/docs/", []string{"docs/a.md", "docs/b/c.md"}, []string{"x/docs/a.md"}},
		{"**/logs", []string{"build/logs/a", "scripts/logs/b", "deeply/nested/logs/c", "logs/d"}, []string{"catalogs/a"}},
		{"/apps/github", []string{"apps/github", "apps/github/x.go"}, []string{"apps/githubx", "x/apps/github"}},
		{".github/workflows/ci.yml", []string{".github/workflows/ci.yml"}, []string{".github/workflows/ci.yaml", "x/.github/workflows/ci.yml"}},
		{"a/**/b", []string{"a/b", "a/x/b", "a/x/y/b/z"}, []string{"ab", "x/a/b"}},
		{"a/**", []string{"a/x", "a/x/y"}, []string{"a", "b/a/x"}},
		{"?.md", []string{"a.md", "x/b.md"}, []string{"ab.md"}},
		{"My\\ File.txt", []string{"My File.txt"}, []string{"MyFile.txt"}},
		// GitHub's paths are case sensitive.
		{"/Docs/", []string{"Docs/a.md"}, []string{"docs/a.md"}},
	}
	for _, c := range cases {
		f := Parse([]byte(c.pattern + " @o"))
		if len(f.Rules) != 1 {
			t.Fatalf("%q: rules %v", c.pattern, f.Rules)
		}
		for _, p := range c.yes {
			if !f.Rules[0].Matches(p) {
				t.Errorf("%q should match %q", c.pattern, p)
			}
		}
		for _, p := range c.no {
			if f.Rules[0].Matches(p) {
				t.Errorf("%q should not match %q", c.pattern, p)
			}
		}
	}
}

func TestOwnersLastMatchWins(t *testing.T) {
	f := Parse([]byte(`# Default owners
*       @global-owner1 @global-owner2
*.js    @js-owner #This is an inline comment.
*.go    docs@example.com
/apps/  @octocat
/apps/github
/scripts/ @doctocat @octocat
/scripts/x.sh   # owners are cut off by the comment
`))
	cases := map[string][]string{
		"README.md":        {"@global-owner1", "@global-owner2"},
		"web/app.js":       {"@js-owner"},
		"main.go":          {"docs@example.com"},
		"apps/web/main.rb": {"@octocat"},
		"apps/github/a.rb": nil,
		"scripts/run.sh":   {"@doctocat", "@octocat"},
		"scripts/x.sh":     nil,
	}
	for path, want := range cases {
		if got := f.Owners(path); !slices.Equal(got, want) {
			t.Errorf("Owners(%q) = %v, want %v", path, got, want)
		}
	}
	var none *File
	if none.Owners("a") != nil {
		t.Error("a nil file owns nothing")
	}
}

func TestParseSkipsUnsupported(t *testing.T) {
	f := Parse([]byte("!/apps/ @a\n*.[ch] @b\n\\#notes @c\n  # indented comment\n/ok @d\n"))
	if len(f.Rules) != 1 || f.Rules[0].Pattern != "/ok" || f.Rules[0].Line != 5 {
		t.Errorf("rules = %+v", f.Rules)
	}
	if len(f.Skipped) != 2 || f.Skipped[0].Line != 1 || f.Skipped[1].Line != 2 {
		t.Errorf("skipped = %+v", f.Skipped)
	}
}

func TestLoadOrder(t *testing.T) {
	root := t.TempDir()
	write := func(p, s string) {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f, err := Load(root)
	if err != nil || f != nil {
		t.Fatalf("no file: %v %v", f, err)
	}
	write("docs/CODEOWNERS", "* @docs")
	write("CODEOWNERS", "* @root")
	if f, _ = Load(root); f.Path != "CODEOWNERS" {
		t.Errorf("path = %s", f.Path)
	}
	write(".github/CODEOWNERS", "* @github")
	if f, _ = Load(root); f.Path != ".github/CODEOWNERS" || f.Owners("a")[0] != "@github" {
		t.Errorf("path = %s", f.Path)
	}
}

func TestLink(t *testing.T) {
	for owner, want := range map[string]string{
		"@octocat":          "https://github.com/octocat",
		"@octo-org/octocat": "https://github.com/orgs/octo-org/teams/octocat",
		"docs@example.com":  "",
		"@":                 "",
	} {
		if got := Link(owner); got != want {
			t.Errorf("Link(%q) = %q, want %q", owner, got, want)
		}
	}
}
