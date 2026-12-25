package catalog

import (
	"fmt"
	"maps"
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
	// Reason is why a Close closes the issue, as GitHub's state_reason says it:
	// completed, not_planned or duplicate. It is empty where only a run knows.
	Reason string
	// Pattern says Arg is a pattern of the values a safe output allows, such as
	// team-*, not one of them.
	Pattern bool
}

// Dynamic says the argument is only known when the workflow runs: a variable,
// or one of the values a pattern allows.
func (e Effect) Dynamic() bool { return e.Pattern || strings.Contains(e.Arg, "$") }

// Operation is one annotated call to GitHub.
type Operation struct {
	Surface Surface
	// Name identifies the call without its arguments: "gh issue close",
	// "POST /repos/{owner}/{repo}/issues", "closeIssue".
	Name    string
	Effects []Effect
	// Field is the Project field an Option effect sets, such as Status, and
	// Owner the owner of a Project a Project effect names by its number.
	Field, Owner string
}

// StatusField is GitHub's own name for the field that says where an item
// stands.
const StatusField = "Status"

// Arg is what the operation's first effect of a kind was applied to, empty
// when it has none.
func (o Operation) Arg(k Kind) string {
	for _, e := range o.Effects {
		if e.Kind == k {
			return e.Arg
		}
	}
	return ""
}

// Parse reads an operation written out in a comment.
func Parse(text string) (Operation, error) {
	args, err := split(repoVar.ReplaceAllString(text, "{owner}/{repo}"))
	if err != nil {
		return Operation{}, err
	}
	if len(args) >= 2 && args[0] == "graphql" {
		return parseMutation(args[1], args[2:])
	}
	op, ok, err := ParseCommand(args)
	if !ok {
		return Operation{}, fmt.Errorf("unknown operation %q: write it as `gh issue …`, `gh pr …`, `gh project …`, `gh api …` or `graphql <mutation>`", text)
	}
	return op, err
}

// ParseCommand reads a command as a script runs it. ok is false for one that is
// no business of livw's: not gh, or gh doing something other than issues and
// pull requests, or a gh pr that changes nothing on GitHub. An error is a call
// about issues or pull requests that livw cannot put into words.
func ParseCommand(args []string) (op Operation, ok bool, err error) {
	if len(args) < 3 || args[0] != "gh" {
		return Operation{}, false, nil
	}
	switch args[1] {
	case "issue":
		return parseCLI("issue", args[2], args[3:])
	case "pr":
		return parseCLI("pr", args[2], args[3:])
	case "api":
		return parseAPI(args[2:])
	case "project":
		return parseProject(args[2], args[3:])
	}
	return Operation{}, false, nil
}

var repoVar = regexp.MustCompile(`\$\{\{\s*github\.repository\s*\}\}|\$\{?GITHUB_REPOSITORY\}?`)

var mutationCall = regexp.MustCompile(`(\w+)\s*\(`)

// Mutations finds the GraphQL mutations about issues and pull requests that a
// query names. The
// query itself is not read, so a script calling one has to say what it does.
func Mutations(query string) []string {
	var out []string
	for _, word := range mutationCall.FindAllStringSubmatch(query, -1) {
		if _, ok := mutations[word[1]]; ok && !slices.Contains(out, word[1]) {
			out = append(out, word[1])
		}
	}
	return out
}

// flag is one option of a gh command. A nil effect is an option that changes
// nothing worth drawing, such as the repository it runs against. A flag
// without a value may still be written --flag=false, which turns it off.
type flag struct {
	effect Kind
	value  bool
}

type command struct {
	effects []Kind
	flags   map[string]flag
	// needs says the command does nothing without one of its options.
	needs bool
	// idle says the command changes nothing on GitHub, whatever its options.
	idle bool
}

var (
	quiet  = flag{"", true}
	toggle = flag{"", false}
	// dry is an option that keeps the command from changing anything.
	dry = flag{none, false}
)

// none is the effect of an option that leaves the call no business of livw's.
const none Kind = "-"

// instead are the kinds an option makes the command do in place of what it
// does without it: edit a comment rather than add one, list rather than
// change.
var instead = []Kind{EditComment, DeleteComment, Read, PREditComment, PRDeleteComment, PRRead, PRAutoMerge, PRNoAutoMerge, PRDraft}

var issueCommands = map[string]command{
	"create": {effects: []Kind{Open}, flags: map[string]flag{
		"--assignee": {Assign, true}, "--label": {Label, true}, "--milestone": {Milestone, true},
		"--type": {Type, true}, "--project": {Project, true}, "--parent": {Relate, true},
		"--blocked-by": {Relate, true}, "--blocking": {Relate, true},
		"--title": quiet, "--body": quiet, "--body-file": quiet, "--template": quiet, "--attach": quiet,
		"--recover": quiet, "--editor": toggle, "--web": toggle,
	}},
	"close": {effects: []Kind{Close}, flags: map[string]flag{
		"--comment": {Comment, true}, "--reason": quiet, "--duplicate-of": quiet,
	}},
	"reopen": {effects: []Kind{Reopen}, flags: map[string]flag{"--comment": {Comment, true}}},
	"comment": {effects: []Kind{Comment}, flags: map[string]flag{
		"--body": quiet, "--body-file": quiet, "--attach": quiet, "--yes": toggle,
		"--editor": toggle, "--web": toggle,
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
		"--list": {Read, false},
	}},
	// The label a list is narrowed to is the state its issues are picked up from.
	"list": {effects: []Kind{Read}, flags: map[string]flag{
		"--label": {Read, true}, "--search": quiet, "--state": quiet, "--json": quiet, "--jq": quiet,
		"--limit": quiet, "--template": quiet, "--mention": quiet, "--app": quiet, "--web": toggle, "--assignee": quiet, "--author": quiet, "--milestone": quiet, "--type": quiet,
	}},
	"view": {effects: []Kind{Read}, flags: map[string]flag{
		"--json": quiet, "--jq": quiet, "--template": quiet, "--comments": toggle, "--web": toggle,
	}},
	"status": {effects: []Kind{Read}, flags: map[string]flag{"--json": quiet, "--jq": quiet, "--template": quiet}},
}

var shorthands = map[string]map[string]string{
	"create":  {"-a": "--assignee", "-l": "--label", "-m": "--milestone", "-t": "--title", "-b": "--body", "-F": "--body-file", "-p": "--project", "-T": "--template"},
	"close":   {"-c": "--comment", "-r": "--reason"},
	"reopen":  {"-c": "--comment"},
	"comment": {"-b": "--body", "-F": "--body-file"},
	"edit":    {"-m": "--milestone", "-t": "--title", "-b": "--body", "-F": "--body-file"},
	"lock":    {"-r": "--reason"},
	"view":    {"-q": "--jq", "-t": "--template", "-c": "--comments", "-w": "--web"},
	"status":  {"-q": "--jq", "-t": "--template"},
	"develop": {"-b": "--base", "-n": "--name", "-c": "--checkout", "-l": "--list"},
	"list":    {"-l": "--label", "-S": "--search", "-s": "--state", "-q": "--jq", "-L": "--limit", "-a": "--assignee", "-A": "--author", "-m": "--milestone", "-t": "--template", "-w": "--web"},
}

// look are the options of a gh command that only says what it finds.
var look = map[string]flag{"--json": quiet, "--jq": quiet, "--template": quiet, "--web": toggle}

func with(base, more map[string]flag) map[string]flag {
	out := maps.Clone(base)
	maps.Copy(out, more)
	return out
}

// prCommands are the gh pr commands, as gh 2.108.0 has them.
var prCommands = map[string]command{
	"create": {effects: []Kind{PROpen}, flags: map[string]flag{
		"--assignee": {PRAssign, true}, "--label": {PRLabel, true}, "--milestone": {PRMilestone, true},
		"--reviewer": {PRRequest, true}, "--project": {Project, true},
		"--attach": quiet, "--base": quiet, "--body": quiet, "--body-file": quiet, "--head": quiet,
		"--recover": quiet, "--template": quiet, "--title": quiet,
		"--draft": toggle, "--editor": toggle, "--fill": toggle, "--fill-first": toggle, "--fill-verbose": toggle,
		"--no-maintainer-edit": toggle, "--web": toggle, "--dry-run": dry,
	}},
	"revert": {effects: []Kind{PROpen}, flags: map[string]flag{
		"--body": quiet, "--body-file": quiet, "--title": quiet, "--draft": toggle,
	}},
	"edit": {needs: true, flags: map[string]flag{
		"--add-label": {PRLabel, true}, "--remove-label": {PRUnlabel, true},
		"--add-assignee": {PRAssign, true}, "--remove-assignee": {PRUnassign, true},
		"--add-reviewer": {PRRequest, true}, "--remove-reviewer": {PRUnrequest, true},
		"--milestone": {PRMilestone, true}, "--remove-milestone": {PRDemilestone, false},
		"--title": {PREdit, true}, "--body": {PREdit, true}, "--body-file": {PREdit, true}, "--base": {PREdit, true},
		"--add-project": {Project, true}, "--remove-project": {Project, true}, "--attach": quiet,
	}},
	"merge": {effects: []Kind{PRMerge}, flags: map[string]flag{
		"--auto": {PRAutoMerge, false}, "--disable-auto": {PRNoAutoMerge, false},
		"--author-email": quiet, "--body": quiet, "--body-file": quiet, "--match-head-commit": quiet, "--subject": quiet,
		"--admin": toggle, "--delete-branch": toggle, "--merge": toggle, "--rebase": toggle, "--squash": toggle,
	}},
	"close": {effects: []Kind{PRClose}, flags: map[string]flag{
		"--comment": {PRComment, true}, "--delete-branch": toggle,
	}},
	"reopen": {effects: []Kind{PRReopen}, flags: map[string]flag{"--comment": {PRComment, true}}},
	"ready":  {effects: []Kind{PRReady}, flags: map[string]flag{"--undo": {PRDraft, false}}},
	"review": {effects: []Kind{PRReview}, flags: map[string]flag{
		"--attach": quiet, "--body": quiet, "--body-file": quiet,
		"--approve": toggle, "--comment": toggle, "--request-changes": toggle,
	}},
	"comment": {effects: []Kind{PRComment}, flags: map[string]flag{
		"--body": quiet, "--body-file": quiet, "--attach": quiet, "--yes": toggle,
		"--editor": toggle, "--web": toggle,
		"--edit-last": {PREditComment, false}, "--delete-last": {PRDeleteComment, false}, "--create-if-none": toggle,
	}},
	"update-branch": {effects: []Kind{PRSync}, flags: map[string]flag{"--rebase": toggle}},
	"lock":          {effects: []Kind{PRLock}, flags: map[string]flag{"--reason": quiet}},
	"unlock":        {effects: []Kind{PRUnlock}},
	// The label a list is narrowed to is the state its pull requests are
	// picked up from.
	"list": {effects: []Kind{PRRead}, flags: with(look, map[string]flag{
		"--label": {PRRead, true}, "--app": quiet, "--assignee": quiet, "--author": quiet, "--base": quiet,
		"--head": quiet, "--limit": quiet, "--search": quiet, "--state": quiet, "--draft": toggle,
	})},
	"view":   {effects: []Kind{PRRead}, flags: with(look, map[string]flag{"--comments": toggle})},
	"status": {effects: []Kind{PRRead}, flags: with(look, map[string]flag{"--conflict-status": toggle})},
	"checks": {effects: []Kind{PRRead}, flags: with(look, map[string]flag{
		"--interval": quiet, "--fail-fast": toggle, "--required": toggle, "--watch": toggle,
	})},
	"diff": {effects: []Kind{PRRead}, flags: map[string]flag{
		"--color": quiet, "--exclude": quiet, "--allow-escape-sequences": toggle, "--name-only": toggle,
		"--patch": toggle, "--web": toggle,
	}},
	// A checkout changes the runner's copy, not GitHub.
	"checkout": {idle: true},
}

var prShorthands = map[string]map[string]string{
	"create":        {"-a": "--assignee", "-B": "--base", "-b": "--body", "-F": "--body-file", "-d": "--draft", "-e": "--editor", "-f": "--fill", "-H": "--head", "-l": "--label", "-m": "--milestone", "-p": "--project", "-r": "--reviewer", "-T": "--template", "-t": "--title", "-w": "--web"},
	"revert":        {"-b": "--body", "-F": "--body-file", "-d": "--draft", "-t": "--title"},
	"edit":          {"-B": "--base", "-b": "--body", "-F": "--body-file", "-m": "--milestone", "-t": "--title"},
	"merge":         {"-A": "--author-email", "-b": "--body", "-F": "--body-file", "-d": "--delete-branch", "-m": "--merge", "-r": "--rebase", "-s": "--squash", "-t": "--subject"},
	"close":         {"-c": "--comment", "-d": "--delete-branch"},
	"reopen":        {"-c": "--comment"},
	"review":        {"-a": "--approve", "-b": "--body", "-F": "--body-file", "-c": "--comment", "-r": "--request-changes"},
	"comment":       {"-b": "--body", "-F": "--body-file", "-e": "--editor", "-w": "--web"},
	"lock":          {"-r": "--reason"},
	"list":          {"-a": "--assignee", "-A": "--author", "-B": "--base", "-d": "--draft", "-H": "--head", "-q": "--jq", "-l": "--label", "-L": "--limit", "-S": "--search", "-s": "--state", "-t": "--template", "-w": "--web"},
	"view":          {"-c": "--comments", "-q": "--jq", "-t": "--template", "-w": "--web"},
	"status":        {"-c": "--conflict-status", "-q": "--jq", "-t": "--template"},
	"checks":        {"-i": "--interval", "-q": "--jq", "-t": "--template", "-w": "--web"},
	"diff":          {"-e": "--exclude", "-w": "--web"},
	"checkout":      {},
	"update-branch": {},
}

// named are the kinds whose argument says something to a reader. A comment's
// text or an issue's number would only crowd the drawing.
var named = []Kind{
	Label, Unlabel, Assign, Unassign, Milestone, Type, Project, Read,
	PRLabel, PRUnlabel, PRAssign, PRUnassign, PRRequest, PRUnrequest, PRMilestone, PRRead,
}

func effects(k Kind, value string) []Effect {
	if !slices.Contains(named, k) {
		return []Effect{{Kind: k}}
	}
	var out []Effect
	for v := range strings.SplitSeq(value, ",") {
		out = append(out, Effect{Kind: k, Arg: strings.TrimSpace(v)})
	}
	return out
}

// parseCLI reads a gh issue or gh pr command. ok is false for one that
// changes nothing on GitHub, such as gh pr checkout.
func parseCLI(group, verb string, args []string) (op Operation, ok bool, err error) {
	name := "gh " + group + " " + verb
	commands, short := issueCommands, shorthands
	if group == "pr" {
		commands, short = prCommands, prShorthands
	}
	cmd, known := commands[verb]
	if !known {
		return Operation{}, true, fmt.Errorf("unknown operation %q", name)
	}
	if cmd.idle {
		return Operation{}, false, nil
	}
	op = Operation{Surface: CLI, Name: name}
	for _, k := range cmd.effects {
		op.Effects = append(op.Effects, Effect{Kind: k})
	}
	given := map[string]string{}
	args = detach(args)
	for i := 0; i < len(args); i++ {
		arg, value, inline := strings.Cut(args[i], "=")
		if !strings.HasPrefix(arg, "-") {
			continue
		}
		if long, ok := short[verb][arg]; ok {
			arg = long
		}
		f, known := cmd.flags[arg]
		if arg == "--repo" || arg == "-R" {
			f, known = quiet, true
		}
		if !known {
			return Operation{}, true, fmt.Errorf("%s has no option %s", name, arg)
		}
		if !f.value && inline && value == "false" {
			continue
		}
		if f.value && !inline {
			if i+1 >= len(args) {
				return Operation{}, true, fmt.Errorf("%s %s needs a value", name, arg)
			}
			i++
			value = args[i]
		}
		given[arg] = value
		switch {
		case f.effect == "":
		case f.effect == none:
			return Operation{}, false, nil
		case slices.Contains(instead, f.effect):
			op.Effects = effects(f.effect, value)
		default:
			op.Effects = append(op.Effects, effects(f.effect, value)...)
		}
	}
	if cmd.needs && len(op.Effects) == 0 {
		return Operation{}, true, fmt.Errorf("%s needs the options that say what it changes, such as --add-label triage", name)
	}
	if group == "issue" && verb == "close" {
		reason := "completed" // what GitHub gives a close that names none
		if r, ok := given["--reason"]; ok {
			reason = closeReason(r)
		}
		if _, ok := given["--duplicate-of"]; ok {
			reason = "duplicate"
		}
		op.Effects[0].Reason = reason
	}
	op.Effects = dedupe(op.Effects)
	return op, true, nil
}

// closeReason is the state_reason a reason given to a close comes to: gh
// writes "not planned" where the API writes not_planned. One known only when
// the workflow runs, or one GitHub would refuse, is empty.
func closeReason(r string) string {
	r = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(r)), " ", "_")
	if slices.Contains([]string{"completed", "not_planned", "duplicate"}, r) {
		return r
	}
	return ""
}

// projectCommands are the gh project commands that change an issue's place on a
// Project. The rest are about the Project itself, not its issues. Each takes
// the flags here as well as --format, --jq and --template.
var projectCommands = map[string]map[string]bool{
	// The value of a flag is true when it takes one.
	"item-add":     {"--owner": true, "--url": true},
	"item-edit":    {"--owner": true, "--url": true, "--field": true, "--value": true, "--id": true, "--project-id": true, "--field-id": true, "--single-select-option-id": true, "--iteration-id": true, "--text": true, "--number": true, "--date": true, "--title": true, "--body": true, "--clear": false},
	"item-archive": {"--owner": true, "--id": true, "--undo": false},
	"item-delete":  {"--owner": true, "--id": true},
}

// parseProject reads a gh project command. The Project is named by the number
// before the flags. item-edit given node ids instead names none, as a node id
// says nothing to a reader.
func parseProject(verb string, args []string) (op Operation, ok bool, err error) {
	flags, ok := projectCommands[verb]
	if !ok {
		return Operation{}, false, nil
	}
	name := "gh project " + verb
	number := ""
	given := map[string]string{}
	args = detach(args)
	for i := 0; i < len(args); i++ {
		arg, _, inline := strings.Cut(args[i], "=")
		if !strings.HasPrefix(arg, "-") {
			if number == "" {
				number = arg
			}
			continue
		}
		if long, ok := map[string]string{"-q": "--jq", "-t": "--template"}[arg]; ok {
			arg = long
		}
		value, known := flags[arg]
		if arg == "--format" || arg == "--jq" || arg == "--template" {
			value, known = true, true
		}
		if !known {
			return Operation{}, true, fmt.Errorf("%s has no option %s", name, arg)
		}
		if value && !inline {
			if i+1 >= len(args) {
				return Operation{}, true, fmt.Errorf("%s %s needs a value", name, arg)
			}
			i++
			given[arg] = args[i]
		} else if value {
			_, given[arg], _ = strings.Cut(args[i], "=")
		}
	}
	op = Operation{Surface: CLI, Name: name, Effects: []Effect{{Kind: Project, Arg: number}}, Owner: given["--owner"]}
	// A field and a value given by name say which option is set.
	if field, option := given["--field"], given["--value"]; field != "" && option != "" {
		op.Field = field
		op.Effects = append(op.Effects, Effect{Kind: Option, Arg: option})
	}
	return op, true, nil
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
	{method: "PATCH", path: "/repos/{owner}/{repo}/issues/{issue_number}/sub_issues/priority", kind: Relate},
	{method: "POST", path: "/repos/{owner}/{repo}/issues/{issue_number}/relates_to", kind: Relate},
	{method: "DELETE", path: "/repos/{owner}/{repo}/issues/{issue_number}/relates_to/{issue_id}", kind: Relate},
	{method: "POST", path: "/repos/{owner}/{repo}/issues/{issue_number}/dependencies/blocked_by", kind: Relate},
	{method: "DELETE", path: "/repos/{owner}/{repo}/issues/{issue_number}/dependencies/blocked_by/{issue_id}", kind: Relate},
	{method: "POST", path: "/repos/{owner}/{repo}/issues/{issue_number}/issue-field-values", kind: Field},
	{method: "PUT", path: "/repos/{owner}/{repo}/issues/{issue_number}/issue-field-values", kind: Field},
	{method: "DELETE", path: "/repos/{owner}/{repo}/issues/{issue_number}/issue-field-values/{issue_field_id}", kind: Unfield},
}

// pullEndpoints are the calls under /pulls that change a pull request.
var pullEndpoints = []endpoint{
	{method: "POST", path: "/repos/{owner}/{repo}/pulls", kind: PROpen},
	{method: "PATCH", path: "/repos/{owner}/{repo}/pulls/{pull_number}", fields: map[string]Kind{"title": PREdit, "body": PREdit, "base": PREdit}},
	{method: "PUT", path: "/repos/{owner}/{repo}/pulls/{pull_number}/merge", kind: PRMerge},
	{method: "PUT", path: "/repos/{owner}/{repo}/pulls/{pull_number}/merge-async", kind: PRMerge},
	{method: "POST", path: "/repos/{owner}/{repo}/pulls/{pull_number}/requested_reviewers", kind: PRRequest, list: "reviewers"},
	{method: "DELETE", path: "/repos/{owner}/{repo}/pulls/{pull_number}/requested_reviewers", kind: PRUnrequest, list: "reviewers"},
	// A review without an event is a draft, which raises nothing until it is
	// submitted.
	{method: "POST", path: "/repos/{owner}/{repo}/pulls/{pull_number}/reviews", kind: PRPendingReview},
	{method: "POST", path: "/repos/{owner}/{repo}/pulls/{pull_number}/reviews/{review_id}/events", kind: PRReview},
	{method: "PUT", path: "/repos/{owner}/{repo}/pulls/{pull_number}/reviews/{review_id}/dismissals", kind: PRDismiss},
	{method: "POST", path: "/repos/{owner}/{repo}/pulls/{pull_number}/comments", kind: PRReviewComment},
	{method: "POST", path: "/repos/{owner}/{repo}/pulls/{pull_number}/comments/{comment_id}/replies", kind: PRReviewComment},
	{method: "PATCH", path: "/repos/{owner}/{repo}/pulls/comments/{comment_id}", kind: PREditReviewComment},
	{method: "DELETE", path: "/repos/{owner}/{repo}/pulls/comments/{comment_id}", kind: PRDeleteReviewComment},
	{method: "PUT", path: "/repos/{owner}/{repo}/pulls/{pull_number}/update-branch", kind: PRSync},
}

// parsePulls reads a call under /pulls. A GET is a look at pull requests, as
// a GET of an issue is a look at issues. The rest of /pulls, such as its
// reactions, is no business of livw's.
func parsePulls(req Request) (Operation, bool, error) {
	if req.Method == "GET" {
		return Operation{Surface: REST, Name: "GET " + req.Path, Effects: []Effect{{Kind: PRRead}}}, true, nil
	}
	for _, e := range pullEndpoints {
		if _, ok := match(e.path, req.Path); e.method != req.Method || !ok {
			continue
		}
		op := Operation{Surface: REST, Name: req.Method + " " + e.path}
		switch {
		case e.list != "" && len(req.Fields[e.list]) > 0:
			for _, v := range req.Fields[e.list] {
				op.Effects = append(op.Effects, effects(e.kind, v)...)
			}
		case e.kind == PRPendingReview && lastOf(req.Fields["event"]) != "" && lastOf(req.Fields["event"]) != "PENDING":
			op.Effects = []Effect{{Kind: PRReview}}
		case e.kind != "":
			op.Effects = []Effect{{Kind: e.kind}}
		}
		if e.kind == "" {
			for _, s := range req.Fields["state"] {
				k, ok := map[string]Kind{"closed": PRClose, "open": PRReopen}[s]
				if !ok {
					return Operation{}, true, fmt.Errorf("state=%s is neither open nor closed", s)
				}
				op.Effects = append(op.Effects, Effect{Kind: k})
			}
			for _, k := range []string{"title", "body", "base"} {
				if len(req.Fields[k]) > 0 {
					op.Effects = append(op.Effects, Effect{Kind: e.fields[k]})
				}
			}
		}
		if len(op.Effects) == 0 {
			return Operation{}, true, fmt.Errorf("%s needs the fields that say what it changes, such as -f state=closed", op.Name)
		}
		op.Effects = dedupe(op.Effects)
		return op, true, nil
	}
	return Operation{}, false, nil
}

// apiFlags are the options of gh api that say nothing about the call, with
// whether each takes a value.
var apiFlags = map[string]bool{
	"--jq": true, "-q": true, "--template": true, "-t": true, "--header": true, "-H": true,
	"--hostname": true, "--cache": true, "--preview": true, "-p": true, "--input": true,
	"--silent": false, "--paginate": false, "--slurp": false, "--include": false, "-i": false, "--verbose": false,
}

// Request is a call gh api makes, as far as it can be told without running
// it. Path has the repository the workflow runs in as {owner}/{repo}, and
// Method is the one gh sends where the call names none.
type Request struct {
	Method, Path string
	Fields       map[string][]string
}

func parseAPI(args []string) (op Operation, ok bool, err error) {
	req, err := ReadAPI(args)
	if err != nil {
		return op, true, err
	}
	if op, ok, err := parseProjectAPI(req); ok {
		return op, true, err
	}
	if parts := strings.Split(req.Path, "/"); len(parts) > 4 && parts[1] == "repos" && parts[4] == "pulls" {
		return parsePulls(req)
	}
	if !strings.Contains(req.Path+"/", "/issues/") {
		return op, false, nil
	}
	op, err = parseREST(req.Method, req.Path, req.Fields)
	return op, true, err
}

// ReadAPI reads the arguments of gh api, after the word api.
func ReadAPI(args []string) (Request, error) {
	var method, path string
	fields := map[string][]string{}
	args = detach(args)
	for i := 0; i < len(args); i++ {
		a, value, inline := args[i], "", false
		if strings.HasPrefix(a, "--") {
			a, value, inline = strings.Cut(a, "=")
		}
		takes, quiet := apiFlags[a]
		carries := slices.Contains([]string{"-X", "--method", "-f", "-F", "--field", "--raw-field"}, a)
		if (takes || carries) && !inline {
			if i+1 >= len(args) {
				return Request{}, fmt.Errorf("gh api %s needs a value", a)
			}
			i++
			value = args[i]
		}
		switch {
		case a == "-X" || a == "--method":
			method = strings.ToUpper(value)
		case carries:
			k, v, _ := strings.Cut(value, "=")
			k = strings.TrimSuffix(k, "[]")
			fields[k] = append(fields[k], v)
		case quiet:
		case strings.HasPrefix(a, "-"):
			return Request{}, fmt.Errorf("gh api has no option %s", a)
		case path == "":
			path, _, _ = strings.Cut("/"+strings.Trim(repoVar.ReplaceAllString(a, "{owner}/{repo}"), "/"), "?")
			// repos/ is always followed by two names, so one variable holds both.
			path = oneVar.ReplaceAllString(path, "/repos/{owner}/{repo}/${1}")
		default:
			return Request{}, fmt.Errorf("gh api: unexpected %q", a)
		}
	}
	if method == "" {
		method = "GET"
		if len(fields) > 0 {
			method = "POST"
		}
	}
	return Request{method, path, fields}, nil
}

var oneVar = regexp.MustCompile(`^/repos/\$\{?\w+\}?/(issues|pulls)\b`)

// projectItems are the calls that change an issue's place on a Project, of an
// organization's or a user's. The Project is named by its owner and number, as
// gh project names it.
var projectItems = []string{
	"/orgs/{org}/projectsV2/{project_number}/items",
	"/users/{username}/projectsV2/{project_number}/items",
}

// parseProjectAPI reads a call about the items of a Project. ok is false for
// any other: one about a Project's views, fields or drafts is no business of
// livw's. A GET is a look at the issues a Project holds, read as a GET of an
// issue is. A PATCH takes its field and option by id, which says nothing to a
// reader: an annotation names them with field= and value=.
func parseProjectAPI(req Request) (op Operation, ok bool, err error) {
	for _, items := range projectItems {
		_, all := match(items, req.Path)
		_, one := match(items+"/{item_id}", req.Path)
		if !all && !one {
			continue
		}
		name := req.Method + " " + items
		if one {
			name += "/{item_id}"
		}
		parts := strings.Split(req.Path, "/")
		op := Operation{Surface: REST, Name: name, Owner: parts[2], Effects: []Effect{{Kind: Project, Arg: parts[4]}}}
		switch {
		case req.Method == "GET":
			op.Effects = []Effect{{Kind: Read}}
		case req.Method == "POST" && all, req.Method == "DELETE" && one:
		case req.Method == "PATCH" && one:
			field, option := lastOf(req.Fields["field"]), lastOf(req.Fields["value"])
			if (field == "") != (option == "") {
				return Operation{}, true, fmt.Errorf("%s: write field= and value= together, such as -f field=Status -f value=Todo", name)
			}
			if option != "" {
				op.Field = field
				op.Effects = append(op.Effects, Effect{Kind: Option, Arg: option})
			}
		default:
			return Operation{}, false, nil
		}
		return op, true, nil
	}
	return Operation{}, false, nil
}

func lastOf(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[len(values)-1]
}

func parseREST(method, path string, fields map[string][]string) (Operation, error) {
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
				op.Effects = append(op.Effects, Effect{Kind: e.kind, Arg: v})
			}
		case strings.HasSuffix(e.path, "{name}"):
			op.Effects = []Effect{{Kind: e.kind, Arg: last}}
		case e.kind != "":
			op.Effects = []Effect{{Kind: e.kind}}
		}
		if e.kind == "" {
			for _, s := range fields["state"] {
				e := Effect{Kind: map[string]Kind{"closed": Close, "open": Reopen}[s]}
				if e.Kind == Close {
					e.Reason = closeReason(lastOf(fields["state_reason"]))
				}
				op.Effects = append(op.Effects, e)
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
// showing, since the mutation itself takes node ids nobody reads. field says
// it also takes field= and option=: the single-select option it sets.
// submits says it takes event=, the event a review is submitted with: one
// with none, or PENDING, only drafts the review.
type mutation struct {
	kind    Kind
	arg     string
	field   bool
	submits bool
}

var mutations = map[string]mutation{
	"createIssue":                   {Open, "", false, false},
	"closeIssue":                    {Close, "", false, false},
	"reopenIssue":                   {Reopen, "", false, false},
	"updateIssue":                   {Edit, "", false, false},
	"deleteIssue":                   {Delete, "", false, false},
	"transferIssue":                 {Transfer, "", false, false},
	"addComment":                    {Comment, "", false, false},
	"updateIssueComment":            {EditComment, "", false, false},
	"deleteIssueComment":            {DeleteComment, "", false, false},
	"addLabelsToLabelable":          {Label, "label", false, false},
	"removeLabelsFromLabelable":     {Unlabel, "label", false, false},
	"clearLabelsFromLabelable":      {Unlabel, "", false, false},
	"addAssigneesToAssignable":      {Assign, "assignee", false, false},
	"removeAssigneesFromAssignable": {Unassign, "assignee", false, false},
	"updateIssueIssueType":          {Type, "type", false, false},
	"lockLockable":                  {Lock, "", false, false},
	"unlockLockable":                {Unlock, "", false, false},
	"pinIssue":                      {Pin, "", false, false},
	"unpinIssue":                    {Unpin, "", false, false},
	"addSubIssue":                   {Relate, "", false, false},
	"removeSubIssue":                {Relate, "", false, false},
	"addBlockedBy":                  {Relate, "", false, false},
	"removeBlockedBy":               {Relate, "", false, false},
	"addProjectV2ItemById":          {Project, "project", false, false},
	"updateProjectV2ItemFieldValue": {Project, "project", true, false},
	"createLinkedBranch":            {Branch, "", false, false},
	// Replacing the assignees is read as assigning them, as a PUT of the
	// labels is read as adding them.
	"replaceActorsForAssignable":  {Assign, "assignee", false, false},
	"setIssueFieldValue":          {Field, "", false, false},
	"createIssueFieldValue":       {Field, "", false, false},
	"updateIssueFieldValue":       {Field, "", false, false},
	"deleteIssueFieldValue":       {Unfield, "", false, false},
	"reprioritizeSubIssue":        {Relate, "", false, false},
	"unmarkIssueAsDuplicate":      {Relate, "", false, false},
	"deleteProjectV2Item":         {Project, "project", false, false},
	"archiveProjectV2Item":        {Project, "project", false, false},
	"unarchiveProjectV2Item":      {Project, "project", false, false},
	"updateProjectV2ItemPosition": {Project, "project", false, false},
	// Clearing a field's value sets no option, so it says no Status.
	"clearProjectV2ItemFieldValue": {Project, "project", false, false},
	// A pull request's own. Labels, assignees, comments and the like go
	// through the mutations above, which say nothing of whether they are an
	// issue's or a pull request's: write such a call as gh pr does it.
	"createPullRequest":               {PROpen, "", false, false},
	"revertPullRequest":               {PROpen, "", false, false},
	"updatePullRequest":               {PREdit, "", false, false},
	"closePullRequest":                {PRClose, "", false, false},
	"reopenPullRequest":               {PRReopen, "", false, false},
	"mergePullRequest":                {PRMerge, "", false, false},
	"markPullRequestReadyForReview":   {PRReady, "", false, false},
	"convertPullRequestToDraft":       {PRDraft, "", false, false},
	"enablePullRequestAutoMerge":      {PRAutoMerge, "", false, false},
	"disablePullRequestAutoMerge":     {PRNoAutoMerge, "", false, false},
	"enqueuePullRequest":              {PREnqueue, "", false, false},
	"dequeuePullRequest":              {PRDequeue, "", false, false},
	"requestReviews":                  {PRRequest, "reviewer", false, false},
	"requestReviewsByLogin":           {PRRequest, "reviewer", false, false},
	"addPullRequestReview":            {PRPendingReview, "", false, true},
	"submitPullRequestReview":         {PRReview, "", false, false},
	"dismissPullRequestReview":        {PRDismiss, "", false, false},
	"addPullRequestReviewComment":     {PRReviewComment, "", false, false},
	"addPullRequestReviewThread":      {PRReviewComment, "", false, false},
	"addPullRequestReviewThreadReply": {PRReviewComment, "", false, false},
	"updatePullRequestBranch":         {PRSync, "", false, false},
}

// ProjectMutation says whether a mutation changes an issue's place on a
// Project, which gh project does by name without GraphQL.
func ProjectMutation(name string) bool {
	return mutations[name].kind == Project
}

func parseMutation(name string, args []string) (Operation, error) {
	m, ok := mutations[name]
	if !ok {
		return Operation{}, fmt.Errorf("unknown mutation %q", name)
	}
	op := Operation{Surface: GraphQL, Name: name}
	option := ""
	for _, a := range args {
		k, v, ok := strings.Cut(a, "=")
		switch {
		case ok && k == m.arg:
			op.Effects = append(op.Effects, effects(m.kind, v)...)
		case ok && m.field && k == "field":
			op.Field = v
		case ok && m.field && k == "option":
			option = v
		case ok && m.submits && k == "event":
			if v != "" && v != "PENDING" {
				m.kind = PRReview
			}
		default:
			return Operation{}, fmt.Errorf("%s: unexpected %q", name, a)
		}
	}
	if (op.Field == "") != (option == "") {
		return Operation{}, fmt.Errorf("%s: write field= and option= together, such as field=Status option=Todo", name)
	}
	if option != "" {
		op.Effects = append(op.Effects, Effect{Kind: Option, Arg: option})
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

// detach parts a short option from a value written against it: -XPOST, -lbug.
func detach(args []string) []string {
	var out []string
	for _, a := range args {
		if len(a) > 2 && a[0] == '-' && a[1] != '-' {
			out = append(out, a[:2], strings.TrimPrefix(a[2:], "="))
		} else {
			out = append(out, a)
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
