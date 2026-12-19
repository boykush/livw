package github

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// Option is one option of a single-select field on a Project. ID is empty for
// an option to create; Color is one of GitHub's names, such as GRAY.
type Option struct {
	ID          string `json:"id,omitempty"`
	Name        string `json:"name"`
	Color       string `json:"color"`
	Description string `json:"description"`
}

// SelectField is a single-select field of a Project.
type SelectField struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Options []Option `json:"options"`
}

// View is a view of a Project. Layout is the API's name, such as BOARD_LAYOUT.
type View struct {
	ID     string `json:"id"`
	Number int    `json:"number"`
	Name   string `json:"name"`
	Layout string `json:"layout"`
	Filter string `json:"filter"`
}

// Project is a Project (v2) with its single-select fields and its views.
type Project struct {
	ID     string
	Title  string
	Fields []SelectField
	Views  []View
}

// ErrUnreachable is a Project the token cannot see: it does not exist, or the
// token has no access to it, which GitHub does not tell apart. GITHUB_TOKEN in
// a workflow run cannot reach a user's Projects at all.
var ErrUnreachable = errors.New("the token cannot reach the Project")

const projectQuery = `query($owner: String!, $number: Int!) {
  repositoryOwner(login: $owner) {
    ... on User { projectV2(number: $number) { ...project } }
    ... on Organization { projectV2(number: $number) { ...project } }
  }
}
fragment project on ProjectV2 {
  id
  title
  fields(first: 100) {
    nodes { ... on ProjectV2SingleSelectField { id name options { id name color description } } }
  }
  views(first: 100) { nodes { id number name layout filter } }
}`

// Project reads Project number of owner, a user or an organization.
func (c *Client) Project(owner string, number int) (*Project, error) {
	var data struct {
		RepositoryOwner *struct {
			ProjectV2 *struct {
				ID     string `json:"id"`
				Title  string `json:"title"`
				Fields struct {
					Nodes []SelectField `json:"nodes"`
				} `json:"fields"`
				Views struct {
					Nodes []View `json:"nodes"`
				} `json:"views"`
			} `json:"projectV2"`
		} `json:"repositoryOwner"`
	}
	err := c.graphQL(projectQuery, map[string]any{"owner": owner, "number": number}, &data)
	// GitHub answers a token with no access in ways that change; any error in
	// the answer is taken as that, so that it never fails a run that skips.
	var answered *graphQLErrors
	if errors.As(err, &answered) && !errors.Is(err, ErrUnreachable) {
		return nil, fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	if err != nil {
		return nil, err
	}
	if data.RepositoryOwner == nil || data.RepositoryOwner.ProjectV2 == nil {
		return nil, fmt.Errorf("%s/%d: %w", owner, number, ErrUnreachable)
	}
	p := data.RepositoryOwner.ProjectV2
	out := &Project{ID: p.ID, Title: p.Title, Views: p.Views.Nodes}
	for _, f := range p.Fields.Nodes {
		// Fields of other types come as empty objects.
		if f.ID != "" {
			out.Fields = append(out.Fields, f)
		}
	}
	return out, nil
}

const updateFieldMutation = `mutation($input: UpdateProjectV2FieldInput!) {
  updateProjectV2Field(input: $input) { clientMutationId }
}`

// SetOptions replaces every option of a single-select field with options. An
// option without an ID is created, and one left out is deleted, taking its
// value off every item that has it.
func (c *Client) SetOptions(fieldID string, options []Option) error {
	input := map[string]any{"fieldId": fieldID, "singleSelectOptions": options}
	return c.graphQL(updateFieldMutation, map[string]any{"input": input}, nil)
}

const updateViewMutation = `mutation($input: UpdateProjectV2ViewInput!) {
  updateProjectV2View(input: $input) { clientMutationId }
}`

// UpdateView changes a view; changes holds only the inputs to change, among
// name, layout and filter.
func (c *Client) UpdateView(viewID string, changes map[string]string) error {
	input := map[string]any{"viewId": viewID}
	for k, v := range changes {
		input[k] = v
	}
	return c.graphQL(updateViewMutation, map[string]any{"input": input}, nil)
}

// GraphQLURL is the GraphQL endpoint beside BaseURL: /graphql on GitHub.com,
// /api/graphql beside /api/v3 on GitHub Enterprise Server.
func (c *Client) GraphQLURL() string {
	if c.GraphQL != "" {
		return c.GraphQL
	}
	base := strings.TrimSuffix(c.BaseURL, "/")
	if b, ok := strings.CutSuffix(base, "/api/v3"); ok {
		return b + "/api/graphql"
	}
	return base + "/graphql"
}

type graphQLError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// graphQLErrors is an answer with errors in it.
type graphQLErrors struct{ msg string }

func (e *graphQLErrors) Error() string { return e.msg }

func (c *Client) graphQL(query string, vars map[string]any, out any) error {
	var res struct {
		Data   json.RawMessage `json:"data"`
		Errors []graphQLError  `json:"errors"`
	}
	err := c.send("POST", c.GraphQLURL(), map[string]any{"query": query, "variables": vars}, &res)
	var status *StatusError
	if errors.As(err, &status) && (status.Code == http.StatusUnauthorized || status.Code == http.StatusForbidden) {
		return fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	if err != nil {
		return err
	}
	if len(res.Errors) > 0 {
		var msgs []string
		unreachable := false
		for _, e := range res.Errors {
			msgs = append(msgs, e.Message)
			switch e.Type {
			case "NOT_FOUND", "FORBIDDEN", "INSUFFICIENT_SCOPES":
				unreachable = true
			}
		}
		err := &graphQLErrors{strings.Join(msgs, "; ")}
		if unreachable {
			return fmt.Errorf("%w: %w", ErrUnreachable, err)
		}
		return err
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(res.Data, out)
}
