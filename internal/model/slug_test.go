package model

import (
	"strings"
	"testing"
)

func TestSlugFrom(t *testing.T) {
	for repo, want := range map[string]string{
		"team/app":                     "team-app",
		" Team/New App.git ":           "team-new-app-git",
		"--a__b--":                     "a-b",
		"":                             "",
		"///":                          "",
		strings.Repeat("a", 62) + "/b": strings.Repeat("a", 62),
	} {
		got := SlugFrom(repo)
		if got != want || (got != "" && !slugPattern.MatchString(got)) {
			t.Errorf("SlugFrom(%q) = %q, want %q", repo, got, want)
		}
	}
}
