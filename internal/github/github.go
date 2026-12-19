// Package github is the little of GitHub's REST and GraphQL APIs that apply
// needs.
package github

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"strings"

	"github.com/caarlos0/env/v11"
)

// DefaultBaseURL is GitHub.com's API.
const DefaultBaseURL = "https://api.github.com"

// Label is a label as the API carries it.
type Label struct {
	Name        string `json:"name"`
	Color       string `json:"color"`
	Description string `json:"description"`
}

// Client calls the API for one repository, "owner/name".
type Client struct {
	BaseURL string
	// GraphQL is the GraphQL endpoint; empty is the one beside BaseURL.
	GraphQL string
	Token   string
	Repo    string
	HTTP    *http.Client
	// PerPage is how many labels one page lists; zero is the most, 100.
	PerPage int
}

// Env is what a workflow run says about the repository and the API.
type Env struct {
	APIURL      string `env:"GITHUB_API_URL" envDefault:"https://api.github.com"`
	GraphQLURL  string `env:"GITHUB_GRAPHQL_URL"`
	Repo        string `env:"GITHUB_REPOSITORY"`
	GHToken     string `env:"GH_TOKEN"`
	GitHubToken string `env:"GITHUB_TOKEN"`
}

// FromEnv builds a client the way a workflow run sets one up: the token from
// GH_TOKEN or GITHUB_TOKEN, the API from GITHUB_API_URL, the repository from
// GITHUB_REPOSITORY or else the git remote of root.
func FromEnv(root string) (*Client, error) {
	e, err := env.ParseAs[Env]()
	if err != nil {
		return nil, err
	}
	return FromValues(root, e)
}

// FromValues builds a client from what the environment says.
func FromValues(root string, e Env) (*Client, error) {
	c := &Client{BaseURL: cmp.Or(e.APIURL, DefaultBaseURL), GraphQL: e.GraphQLURL, Token: cmp.Or(e.GHToken, e.GitHubToken), Repo: e.Repo}
	if c.Repo == "" {
		out, err := exec.Command("git", "-C", root, "remote", "get-url", "origin").Output()
		if err != nil {
			return nil, errors.New("set GITHUB_REPOSITORY to owner/name: there is no git remote origin to read it from")
		}
		if c.Repo = RepoOf(strings.TrimSpace(string(out))); c.Repo == "" {
			return nil, fmt.Errorf("set GITHUB_REPOSITORY to owner/name: the remote %s is not on GitHub", strings.TrimSpace(string(out)))
		}
	}
	return c, nil
}

var remote = regexp.MustCompile(`github\.com[:/]([^/]+)/([^/]+?)(?:\.git)?/?$`)

// RepoOf reads owner/name from a remote's URL, and is empty for one elsewhere.
func RepoOf(u string) string {
	m := remote.FindStringSubmatch(u)
	if m == nil {
		return ""
	}
	return m[1] + "/" + m[2]
}

// Labels lists every label of the repository.
func (c *Client) Labels() ([]Label, error) {
	per := c.PerPage
	if per == 0 {
		per = 100
	}
	var out []Label
	for page := 1; ; page++ {
		var got []Label
		if err := c.do("GET", fmt.Sprintf("/repos/%s/labels?per_page=%d&page=%d", c.Repo, per, page), nil, &got); err != nil {
			return nil, err
		}
		out = append(out, got...)
		if len(got) < per {
			return out, nil
		}
	}
}

// CreateLabel adds a label to the repository.
func (c *Client) CreateLabel(l Label) error {
	return c.do("POST", fmt.Sprintf("/repos/%s/labels", c.Repo), l, nil)
}

// UpdateLabel changes the label named name to l, its name's case included.
func (c *Client) UpdateLabel(name string, l Label) error {
	body := map[string]string{"new_name": l.Name, "color": l.Color, "description": l.Description}
	return c.do("PATCH", fmt.Sprintf("/repos/%s/labels/%s", c.Repo, url.PathEscape(name)), body, nil)
}

// StatusError is a response that is not a success.
type StatusError struct {
	Method, URL string
	Code        int
	Status      string
	Body        string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("%s %s: %s: %s", e.Method, e.URL, e.Status, e.Body)
}

func (c *Client) do(method, path string, in, out any) error {
	err := c.send(method, strings.TrimSuffix(c.BaseURL, "/")+path, in, out)
	if s, ok := err.(*StatusError); ok {
		s.URL = path
	}
	return err
}

func (c *Client) send(method, u string, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, u, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	res, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode/100 != 2 {
		return &StatusError{Method: method, URL: u, Code: res.StatusCode, Status: res.Status, Body: strings.TrimSpace(string(data))}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}
