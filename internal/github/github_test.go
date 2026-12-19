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
