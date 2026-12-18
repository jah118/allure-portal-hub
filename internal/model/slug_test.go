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

func FuzzSlugFrom(f *testing.F) {
	for _, repo := range []string{"team/app", " Team/New App.git ", "--a__b--", "", strings.Repeat("a", 62) + "/b"} {
		f.Add(repo)
	}
	f.Fuzz(func(t *testing.T, repo string) {
		got := SlugFrom(repo)
		if got != "" && !slugPattern.MatchString(got) {
			t.Fatalf("SlugFrom(%q) = %q, not a valid slug", repo, got)
		}
		if again := SlugFrom(got); again != got {
			t.Fatalf("SlugFrom(%q) = %q, not stable: %q", repo, got, again)
		}
	})
}
