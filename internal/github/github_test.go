package github

import "testing"

func TestRepoOf(t *testing.T) {
	for u, want := range map[string]string{
		"https://github.com/boykush/livw.git":   "boykush/livw",
		"https://github.com/boykush/livw":       "boykush/livw",
		"git@github.com:boykush/livw.git":       "boykush/livw",
		"ssh://git@github.com/boykush/livw.git": "boykush/livw",
		"https://gitlab.com/boykush/livw.git":   "",
	} {
		if got := RepoOf(u); got != want {
			t.Errorf("%s: got %q, want %q", u, got, want)
		}
	}
}

func TestFromValues(t *testing.T) {
	c, err := FromValues(t.TempDir(), Env{Repo: "o/r", GitHubToken: "b"})
	if err != nil {
		t.Fatal(err)
	}
	if c.BaseURL != DefaultBaseURL || c.Token != "b" || c.Repo != "o/r" {
		t.Errorf("got %+v", c)
	}
	if c, _ := FromValues("", Env{Repo: "o/r", GHToken: "a", GitHubToken: "b"}); c.Token != "a" {
		t.Errorf("token %q, want GH_TOKEN's", c.Token)
	}
}

func TestGraphQLURL(t *testing.T) {
	for base, want := range map[string]string{
		"https://api.github.com":          "https://api.github.com/graphql",
		"https://ghe.example.com/api/v3/": "https://ghe.example.com/api/graphql",
		"https://ghe.example.com/api/v3":  "https://ghe.example.com/api/graphql",
	} {
		if got := (&Client{BaseURL: base}).GraphQLURL(); got != want {
			t.Errorf("%s: got %s, want %s", base, got, want)
		}
	}
	if got := (&Client{BaseURL: "x", GraphQL: "y"}).GraphQLURL(); got != "y" {
		t.Errorf("got %s, want GITHUB_GRAPHQL_URL's", got)
	}
}
