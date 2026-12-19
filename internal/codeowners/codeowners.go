// Package codeowners reads a repository's CODEOWNERS file the way GitHub does,
// to say who owns a file. It only parses: owners are kept as written, and
// whether they exist or can review is GitHub's to say.
package codeowners

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Places are where GitHub looks for the file, in the order it looks.
var Places = []string{".github/CODEOWNERS", "CODEOWNERS", "docs/CODEOWNERS"}

// File is a parsed CODEOWNERS file.
type File struct {
	// Path is where the file was found, from the repository's root.
	Path  string
	Rules []Rule
	// Skipped are the lines GitHub skips as invalid.
	Skipped []Skipped
}

// Rule is one line: a pattern and the owners of what it matches. No owners
// means what it matches has none.
type Rule struct {
	Pattern string
	Owners  []string
	Line    int
	re      *regexp.Regexp
}

// Skipped is a line GitHub does not read, and why.
type Skipped struct {
	Line   int
	Reason string
}

// Load reads the first CODEOWNERS file under root. It is nil when there is
// none.
func Load(root string) (*File, error) {
	for _, p := range Places {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		f := Parse(data)
		f.Path = p
		return f, nil
	}
	return nil, nil
}

// Parse reads the lines of a CODEOWNERS file.
func Parse(data []byte) *File {
	f := &File{}
	for i, raw := range strings.Split(string(data), "\n") {
		fields := split(strings.TrimSpace(raw))
		if len(fields) == 0 {
			continue
		}
		pattern, owners := fields[0], fields[1:]
		for j, o := range owners {
			if strings.HasPrefix(o, "#") {
				owners = owners[:j]
				break
			}
		}
		if reason := unsupported(pattern); reason != "" {
			f.Skipped = append(f.Skipped, Skipped{i + 1, reason})
			continue
		}
		f.Rules = append(f.Rules, Rule{Pattern: pattern, Owners: owners, Line: i + 1, re: compile(pattern)})
	}
	return f
}

// split cuts a line at its spaces, keeping a space escaped with a backslash.
// A line that starts with # is a comment, even with a backslash before it.
func split(line string) []string {
	if line == "" || line[0] == '#' || strings.HasPrefix(line, `\#`) {
		return nil
	}
	var out []string
	var cur strings.Builder
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == '\\' && i+1 < len(line) && line[i+1] == ' ':
			cur.WriteString(`\ `)
			i++
		case c == ' ' || c == '\t':
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteByte(c)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// unsupported names the gitignore syntax GitHub's docs say CODEOWNERS lacks.
func unsupported(pattern string) string {
	switch {
	case strings.HasPrefix(pattern, "!"):
		return "negation with ! is not supported"
	case strings.ContainsAny(pattern, "[]"):
		return "character ranges with [ ] are not supported"
	}
	return ""
}

// compile turns a pattern into a regular expression over a slash-separated
// path from the root. As in GitHub's examples, a pattern ending in /* matches
// only what is directly in that directory; any other also matches what is
// below a directory it names.
func compile(pattern string) *regexp.Regexp {
	dir := strings.HasSuffix(pattern, "/")
	p := strings.TrimSuffix(pattern, "/")
	anchored := strings.Contains(p, "/")
	p = strings.TrimPrefix(p, "/")
	var b strings.Builder
	if anchored {
		b.WriteString("^")
	} else {
		b.WriteString("^(?:.*/)?")
	}
	for i := 0; i < len(p); i++ {
		switch c := p[i]; {
		case strings.HasPrefix(p[i:], "**/") && (i == 0 || p[i-1] == '/'):
			b.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(p[i:], "**") && i+2 == len(p) && (i == 0 || p[i-1] == '/'):
			b.WriteString(".*")
			i++
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		case c == '\\' && i+1 < len(p):
			i++
			b.WriteString(regexp.QuoteMeta(p[i : i+1]))
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	switch {
	case dir:
		b.WriteString("/.*$")
	case strings.HasSuffix(p, "/*") || p == "*":
		b.WriteString("$")
	default:
		b.WriteString("(?:/.*)?$")
	}
	return regexp.MustCompile(b.String())
}

// Matches says whether the rule's pattern matches a file, given by its
// slash-separated path from the root.
func (r Rule) Matches(path string) bool { return r.re.MatchString(strings.TrimPrefix(path, "/")) }

// Owners gives the owners of a file: those of the last line that matches it.
// Nil on a nil File, when no line matches, or when that line names none.
func (f *File) Owners(path string) []string {
	if f == nil {
		return nil
	}
	for i := len(f.Rules) - 1; i >= 0; i-- {
		if f.Rules[i].Matches(path) {
			return f.Rules[i].Owners
		}
	}
	return nil
}

// Link is the GitHub page of an owner, where its text alone says it: a user's
// profile or a team's page. An email address has none.
func Link(owner string) string {
	name, ok := strings.CutPrefix(owner, "@")
	if !ok || name == "" {
		return ""
	}
	if org, team, ok := strings.Cut(name, "/"); ok {
		return "https://github.com/orgs/" + org + "/teams/" + team
	}
	return "https://github.com/" + name
}
