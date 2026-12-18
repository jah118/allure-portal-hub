package model

import (
	"strings"
	"testing"
	"unicode"
)

// Outcome picks the badge a report shows, so each rule and its precedence is pinned here.
func TestSummaryOutcome(t *testing.T) {
	for _, tc := range []struct {
		name string
		s    Summary
		want string
	}{
		{"one failure", Summary{Failed: 1, Passed: 9, Total: 10}, "failures"},
		{"one broken", Summary{Broken: 1, Total: 1}, "failures"},
		{"failed status without counts", Summary{Status: "failed", Passed: 1, Total: 1}, "failures"},
		{"broken status without counts", Summary{Status: "broken", Passed: 1, Total: 1}, "failures"},
		{"failures beat an empty run", Summary{Failed: 1}, "failures"},
		{"no tests", Summary{}, "empty"},
		{"empty beats unknown", Summary{Unknown: 1}, "empty"},
		{"unknown result", Summary{Unknown: 1, Passed: 1, Total: 2}, "unknown"},
		{"unknown beats skipped", Summary{Unknown: 1, Skipped: 1, Total: 1}, "unknown"},
		{"all skipped", Summary{Skipped: 2, Total: 2}, "skipped"},
		{"some skipped", Summary{Skipped: 1, Passed: 1, Total: 2}, "passed"},
		{"all passed", Summary{Passed: 3, Total: 3, Status: "passed"}, "passed"},
	} {
		if got := tc.s.Outcome(); got != tc.want {
			t.Errorf("%s: %+v gave %q, want %q", tc.name, tc.s, got, tc.want)
		}
	}
}

func TestLengthLimitsAreInclusive(t *testing.T) {
	if got := SlugFrom(strings.Repeat("e", 63)); got != strings.Repeat("e", 63) {
		t.Errorf("63-character slug shortened to %q", got)
	}
	if got := SlugFrom(strings.Repeat("f", 64)); got != strings.Repeat("f", 63) {
		t.Errorf("64-character slug became %q", got)
	}

	base := "https://ci.example/"
	if err := ValidateURL(base + strings.Repeat("u", 2048-len(base))); err != nil {
		t.Errorf("2048-byte URL rejected: %v", err)
	}
	if ValidateURL(base+strings.Repeat("u", 2049-len(base))) == nil {
		t.Error("2049-byte URL accepted")
	}

	p := NewProject()
	p.Slug, p.Name = "app", strings.Repeat("n", 200)
	if err := p.Validate(); err != nil {
		t.Errorf("200-byte project name rejected: %v", err)
	}
	p.Name += "n"
	if p.Validate() == nil {
		t.Error("201-byte project name accepted")
	}
	p.Name = "   "
	if p.Validate() == nil {
		t.Error("blank project name accepted")
	}

	if !ValidBranch(strings.Repeat("b", 255)) || ValidBranch(strings.Repeat("b", 256)) {
		t.Error("branch names must allow 255 bytes and refuse 256")
	}
}

func TestValidateURL(t *testing.T) {
	for _, ok := range []string{"", "http://ci.example", "https://ci.example/run/1?x=y"} {
		if err := ValidateURL(ok); err != nil {
			t.Errorf("ValidateURL(%q): %v", ok, err)
		}
	}
	for _, bad := range []string{"ftp://ci.example", "javascript:alert(1)", "/relative", "https://", "https://u@ci.example", "https://u:p@ci.example", "http://[::1"} {
		if ValidateURL(bad) == nil {
			t.Errorf("ValidateURL(%q) accepted", bad)
		}
	}
}

func FuzzValidateURL(f *testing.F) {
	for _, s := range []string{"", "https://ci.example/run/1", "HTTP://ci.example", "javascript:alert(1)", " https://ci.example",
		"https://ci.example/#\u0085", "https://ci.example/#%0A",
		"https://user:secret@ci.example", "https:ci.example", "https:///ci.example", "//ci.example"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if ValidateURL(s) != nil || s == "" {
			return
		}
		scheme, authority, ok := strings.Cut(s, "://")
		if i := strings.IndexAny(authority, "/?#"); i >= 0 {
			authority = authority[:i]
		}
		if !ok || (!strings.EqualFold(scheme, "http") && !strings.EqualFold(scheme, "https")) ||
			authority == "" || strings.Contains(authority, "@") || len(s) > 2048 || strings.ContainsFunc(s, unicode.IsControl) {
			t.Fatalf("accepted %q", s)
		}
	})
}
