package cmd

import "testing"

func TestKinds(t *testing.T) {
	for only, want := range map[string][2]bool{"": {true, true}, "labels": {true, false}, "projects": {false, true}} {
		l, p, err := kinds(only)
		if err != nil || l != want[0] || p != want[1] {
			t.Errorf("%q: got %v %v %v, want %v", only, l, p, err, want)
		}
	}
	if _, _, err := kinds("views"); err == nil {
		t.Error("views: want an error")
	}
}
