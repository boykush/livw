package catalog

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Surface is the way an operation reaches GitHub.
type Surface string

const (
	CLI     Surface = "gh"
	REST    Surface = "REST"
	GraphQL Surface = "GraphQL"
)

// Effect is one kind of change, with what it was applied to: the label added,
// the person assigned.
type Effect struct {
	Kind Kind
	Arg  string
}

// Dynamic says the argument is only known when the workflow runs.
func (e Effect) Dynamic() bool { return strings.Contains(e.Arg, "$") }

// Operation is one annotated call to GitHub.
type Operation struct {
	Surface Surface
	// Name identifies the call without its arguments: "gh issue close",
	// "POST /repos/{owner}/{repo}/issues", "closeIssue".
	Name    string
	Effects []Effect
}

// Parse reads what follows the marker in an annotation.
func Parse(text string) (Operation, error) {
	args, err := split(repoVar.ReplaceAllString(text, "{owner}/{repo}"))
	if err != nil {
		return Operation{}, err
	}
	switch {
	case len(args) >= 3 && args[0] == "gh" && args[1] == "issue":
		return parseIssue(args[2], args[3:])
	case len(args) >= 3 && args[0] == "gh" && args[1] == "api" && args[2] != "graphql":
		return parseREST(args[2:])
	case len(args) >= 2 && args[0] == "graphql":
		return parseMutation(args[1], args[2:])
	}
	return Operation{}, fmt.Errorf("unknown operation %q: write it as `gh issue …`, `gh api …` or `graphql <mutation>`", text)
}

var repoVar = regexp.MustCompile(`\$\{\{\s*github\.repository\s*\}\}|\$\{?GITHUB_REPOSITORY\}?`)

// flag is one option of a gh command. A nil effect is an option that changes
// nothing worth drawing, such as the repository it runs against.
type flag struct {
	effect Kind
	value  bool
}

type command struct {
	effects []Kind
	flags   map[string]flag
	// needs says the command does nothing without one of its options.
	needs bool
}

var (
	quiet  = flag{"", true}
	toggle = flag{"", false}
)

var issueCommands = map[string]command{
	"create": {effects: []Kind{Open}, flags: map[string]flag{
		"--assignee": {Assign, true}, "--label": {Label, true}, "--milestone": {Milestone, true},
		"--type": {Type, true}, "--project": {Project, true}, "--parent": {Relate, true},
		"--blocked-by": {Relate, true}, "--blocking": {Relate, true},
		"--title": quiet, "--body": quiet, "--body-file": quiet, "--template": quiet, "--attach": quiet,
	}},
	"close": {effects: []Kind{Close}, flags: map[string]flag{
		"--comment": {Comment, true}, "--reason": quiet, "--duplicate-of": quiet,
	}},
	"reopen": {effects: []Kind{Reopen}, flags: map[string]flag{"--comment": {Comment, true}}},
	"comment": {effects: []Kind{Comment}, flags: map[string]flag{
		"--body": quiet, "--body-file": quiet, "--attach": quiet, "--yes": toggle,
		"--edit-last": {EditComment, false}, "--delete-last": {DeleteComment, false}, "--create-if-none": toggle,
	}},
	"edit": {needs: true, flags: map[string]flag{
		"--add-label": {Label, true}, "--remove-label": {Unlabel, true},
		"--add-assignee": {Assign, true}, "--remove-assignee": {Unassign, true},
		"--milestone": {Milestone, true}, "--remove-milestone": {Demilestone, false},
		"--type": {Type, true}, "--remove-type": {Untype, false},
		"--title": {Edit, true}, "--body": {Edit, true}, "--body-file": {Edit, true}, "--attach": quiet,
		"--add-project": {Project, true}, "--remove-project": {Project, true},
		"--parent": {Relate, true}, "--remove-parent": {Relate, false},
		"--add-sub-issue": {Relate, true}, "--remove-sub-issue": {Relate, true},
		"--add-blocked-by": {Relate, true}, "--remove-blocked-by": {Relate, true},
		"--add-blocking": {Relate, true}, "--remove-blocking": {Relate, true},
	}},
	"lock":     {effects: []Kind{Lock}, flags: map[string]flag{"--reason": quiet}},
	"unlock":   {effects: []Kind{Unlock}},
	"pin":      {effects: []Kind{Pin}},
	"unpin":    {effects: []Kind{Unpin}},
	"transfer": {effects: []Kind{Transfer}},
	"delete":   {effects: []Kind{Delete}, flags: map[string]flag{"--yes": toggle}},
	"develop": {effects: []Kind{Branch}, flags: map[string]flag{
		"--base": quiet, "--name": quiet, "--branch-repo": quiet, "--checkout": toggle,
	}},
	// The label a list is narrowed to is the state its issues are picked up from.
	"list": {effects: []Kind{Read}, flags: map[string]flag{
		"--label": {Read, true}, "--search": quiet, "--state": quiet, "--json": quiet, "--jq": quiet,
		"--limit": quiet, "--assignee": quiet, "--author": quiet, "--milestone": quiet, "--type": quiet,
	}},
	"view": {effects: []Kind{Read}, flags: map[string]flag{
		"--json": quiet, "--jq": quiet, "--template": quiet, "--comments": toggle,
	}},
	"status": {effects: []Kind{Read}},
}

var shorthands = map[string]map[string]string{
	"create":  {"-a": "--assignee", "-l": "--label", "-m": "--milestone", "-t": "--title", "-b": "--body", "-F": "--body-file", "-p": "--project", "-T": "--template"},
	"close":   {"-c": "--comment", "-r": "--reason"},
	"reopen":  {"-c": "--comment"},
	"comment": {"-b": "--body", "-F": "--body-file"},
	"edit":    {"-m": "--milestone", "-t": "--title", "-b": "--body", "-F": "--body-file"},
	"lock":    {"-r": "--reason"},
	"list":    {"-l": "--label", "-S": "--search", "-s": "--state", "-q": "--jq", "-L": "--limit", "-a": "--assignee", "-A": "--author", "-m": "--milestone"},
}

// named are the kinds whose argument says something to a reader. A comment's
// text or an issue's number would only crowd the drawing.
var named = []Kind{Label, Unlabel, Assign, Unassign, Milestone, Type, Project, Read}

func effects(k Kind, value string) []Effect {
	if !slices.Contains(named, k) {
		return []Effect{{Kind: k}}
	}
	var out []Effect
	for v := range strings.SplitSeq(value, ",") {
		out = append(out, Effect{k, strings.TrimSpace(v)})
	}
	return out
}

func parseIssue(verb string, args []string) (Operation, error) {
	name := "gh issue " + verb
	cmd, ok := issueCommands[verb]
	if !ok {
		return Operation{}, fmt.Errorf("unknown operation %q", name)
	}
	op := Operation{Surface: CLI, Name: name}
	for _, k := range cmd.effects {
		op.Effects = append(op.Effects, Effect{Kind: k})
	}
	for i := 0; i < len(args); i++ {
		arg, value, inline := strings.Cut(args[i], "=")
		if !strings.HasPrefix(arg, "-") {
			continue
		}
		if long, ok := shorthands[verb][arg]; ok {
			arg = long
		}
		f, ok := cmd.flags[arg]
		if arg == "--repo" || arg == "-R" {
			f, ok = quiet, true
		}
		if !ok {
			return Operation{}, fmt.Errorf("%s has no option %s", name, arg)
		}
		if f.value && !inline {
			if i+1 >= len(args) {
				return Operation{}, fmt.Errorf("%s %s needs a value", name, arg)
			}
			i++
			value = args[i]
		}
		switch f.effect {
		case "":
		case EditComment, DeleteComment, Read:
			op.Effects = effects(f.effect, value)
		default:
			op.Effects = append(op.Effects, effects(f.effect, value)...)
		}
	}
	if cmd.needs && len(op.Effects) == 0 {
		return Operation{}, fmt.Errorf("%s needs the options that say what it changes, such as --add-label triage", name)
	}
	op.Effects = dedupe(op.Effects)
	return op, nil
}

type endpoint struct {
	method, path string
	kind         Kind
	// fields are the request fields that carry effects of their own.
	fields map[string]Kind
	// list is the field whose items are the arguments of kind.
	list string
}

var endpoints = []endpoint{
	{method: "POST", path: "/repos/{owner}/{repo}/issues", kind: Open, fields: map[string]Kind{"labels": Label, "assignees": Assign, "milestone": Milestone, "type": Type}},
	{method: "PATCH", path: "/repos/{owner}/{repo}/issues/{issue_number}", fields: map[string]Kind{"title": Edit, "body": Edit, "labels": Label, "assignees": Assign, "milestone": Milestone, "type": Type}},
	{method: "POST", path: "/repos/{owner}/{repo}/issues/{issue_number}/comments", kind: Comment},
	{method: "PATCH", path: "/repos/{owner}/{repo}/issues/comments/{comment_id}", kind: EditComment},
	{method: "DELETE", path: "/repos/{owner}/{repo}/issues/comments/{comment_id}", kind: DeleteComment},
	{method: "POST", path: "/repos/{owner}/{repo}/issues/{issue_number}/labels", kind: Label, list: "labels"},
	{method: "PUT", path: "/repos/{owner}/{repo}/issues/{issue_number}/labels", kind: Label, list: "labels"},
	{method: "DELETE", path: "/repos/{owner}/{repo}/issues/{issue_number}/labels", kind: Unlabel},
	{method: "DELETE", path: "/repos/{owner}/{repo}/issues/{issue_number}/labels/{name}", kind: Unlabel},
	{method: "POST", path: "/repos/{owner}/{repo}/issues/{issue_number}/assignees", kind: Assign, list: "assignees"},
	{method: "DELETE", path: "/repos/{owner}/{repo}/issues/{issue_number}/assignees", kind: Unassign, list: "assignees"},
	{method: "PUT", path: "/repos/{owner}/{repo}/issues/{issue_number}/lock", kind: Lock},
	{method: "DELETE", path: "/repos/{owner}/{repo}/issues/{issue_number}/lock", kind: Unlock},
	{method: "POST", path: "/repos/{owner}/{repo}/issues/{issue_number}/sub_issues", kind: Relate},
	{method: "DELETE", path: "/repos/{owner}/{repo}/issues/{issue_number}/sub_issue", kind: Relate},
}

func parseREST(args []string) (Operation, error) {
	var method, path string
	fields := map[string][]string{}
	for i := 0; i < len(args); i++ {
		next := func() (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("gh api %s needs a value", args[i])
			}
			i++
			return args[i], nil
		}
		switch a := args[i]; {
		case a == "-X" || a == "--method":
			v, err := next()
			if err != nil {
				return Operation{}, err
			}
			method = strings.ToUpper(v)
		case a == "-f" || a == "-F" || a == "--field" || a == "--raw-field":
			v, err := next()
			if err != nil {
				return Operation{}, err
			}
			k, v, _ := strings.Cut(v, "=")
			k = strings.TrimSuffix(k, "[]")
			fields[k] = append(fields[k], v)
		case strings.HasPrefix(a, "-"):
			return Operation{}, fmt.Errorf("gh api has no option %s here: write only the method, the path and the fields", a)
		case path == "":
			path = "/" + strings.Trim(a, "/")
		default:
			return Operation{}, fmt.Errorf("gh api: unexpected %q", a)
		}
	}
	if method == "" {
		method = "GET"
		if len(fields) > 0 {
			method = "POST"
		}
	}
	if method == "GET" && strings.HasPrefix(path, "/repos/") {
		return Operation{Surface: REST, Name: "GET " + path, Effects: []Effect{{Kind: Read}}}, nil
	}
	for _, e := range endpoints {
		last, ok := match(e.path, path)
		if e.method != method || !ok {
			continue
		}
		op := Operation{Surface: REST, Name: method + " " + e.path}
		switch {
		case e.list != "" && len(fields[e.list]) > 0:
			for _, v := range fields[e.list] {
				op.Effects = append(op.Effects, Effect{e.kind, v})
			}
		case strings.HasSuffix(e.path, "{name}"):
			op.Effects = []Effect{{e.kind, last}}
		case e.kind != "":
			op.Effects = []Effect{{Kind: e.kind}}
		}
		if e.kind == "" {
			for _, s := range fields["state"] {
				op.Effects = append(op.Effects, Effect{Kind: map[string]Kind{"closed": Close, "open": Reopen}[s]})
				if s != "closed" && s != "open" {
					return Operation{}, fmt.Errorf("state=%s is neither open nor closed", s)
				}
			}
		}
		for _, k := range []string{"title", "body", "labels", "assignees", "milestone", "type"} {
			if kind, ok := e.fields[k]; ok {
				for _, v := range fields[k] {
					op.Effects = append(op.Effects, effects(kind, v)...)
				}
			}
		}
		if len(op.Effects) == 0 {
			return Operation{}, fmt.Errorf("%s needs the fields that say what it changes, such as -f state=closed", op.Name)
		}
		op.Effects = dedupe(op.Effects)
		return op, nil
	}
	return Operation{}, fmt.Errorf("unknown operation %q", method+" "+path)
}

// match compares a path with a template, and gives back its last segment.
func match(template, path string) (string, bool) {
	t, p := strings.Split(template, "/"), strings.Split(path, "/")
	if len(t) != len(p) {
		return "", false
	}
	for i := range t {
		if !strings.HasPrefix(t[i], "{") && t[i] != p[i] {
			return "", false
		}
	}
	return p[len(p)-1], true
}

// mutation is a GraphQL call. arg names the key=value whose value is worth
// showing, since the mutation itself takes node ids nobody reads.
type mutation struct {
	kind Kind
	arg  string
}

var mutations = map[string]mutation{
	"createIssue":                   {Open, ""},
	"closeIssue":                    {Close, ""},
	"reopenIssue":                   {Reopen, ""},
	"updateIssue":                   {Edit, ""},
	"deleteIssue":                   {Delete, ""},
	"transferIssue":                 {Transfer, ""},
	"addComment":                    {Comment, ""},
	"updateIssueComment":            {EditComment, ""},
	"deleteIssueComment":            {DeleteComment, ""},
	"addLabelsToLabelable":          {Label, "label"},
	"removeLabelsFromLabelable":     {Unlabel, "label"},
	"clearLabelsFromLabelable":      {Unlabel, ""},
	"addAssigneesToAssignable":      {Assign, "assignee"},
	"removeAssigneesFromAssignable": {Unassign, "assignee"},
	"updateIssueIssueType":          {Type, "type"},
	"lockLockable":                  {Lock, ""},
	"unlockLockable":                {Unlock, ""},
	"pinIssue":                      {Pin, ""},
	"unpinIssue":                    {Unpin, ""},
	"addSubIssue":                   {Relate, ""},
	"removeSubIssue":                {Relate, ""},
	"addBlockedBy":                  {Relate, ""},
	"removeBlockedBy":               {Relate, ""},
	"addProjectV2ItemById":          {Project, "project"},
	"updateProjectV2ItemFieldValue": {Project, "project"},
	"createLinkedBranch":            {Branch, ""},
}

func parseMutation(name string, args []string) (Operation, error) {
	m, ok := mutations[name]
	if !ok {
		return Operation{}, fmt.Errorf("unknown mutation %q", name)
	}
	op := Operation{Surface: GraphQL, Name: name}
	for _, a := range args {
		k, v, ok := strings.Cut(a, "=")
		if !ok || k != m.arg {
			return Operation{}, fmt.Errorf("%s: unexpected %q", name, a)
		}
		op.Effects = append(op.Effects, effects(m.kind, v)...)
	}
	if len(op.Effects) == 0 {
		op.Effects = []Effect{{Kind: m.kind}}
	}
	return op, nil
}

func dedupe(in []Effect) []Effect {
	var out []Effect
	for _, e := range in {
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out
}

// split cuts a command line at spaces, keeping quoted words and ${{ }} whole.
func split(s string) ([]string, error) {
	var out []string
	var b strings.Builder
	var quote rune
	inWord, depth := false, 0
	rs := []rune(s)
	for i, c := range rs {
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				b.WriteRune(c)
			}
		case c == '\'' || c == '"':
			quote, inWord = c, true
		case (c == ' ' || c == '\t') && depth == 0:
			if inWord {
				out = append(out, b.String())
				b.Reset()
				inWord = false
			}
		default:
			if c == '{' && i > 0 && (rs[i-1] == '$' || rs[i-1] == '{') {
				depth++
			} else if c == '}' && depth > 0 {
				depth--
			}
			b.WriteRune(c)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("unclosed quote in %q", s)
	}
	if inWord {
		out = append(out, b.String())
	}
	return out, nil
}
