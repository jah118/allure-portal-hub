package model

import (
	"net/url"
	"strings"
	"testing"
)

func TestBranchURL(t *testing.T) {
	for _, tc := range []struct {
		name, repository, template, want string
	}{
		{"GitHub", "https://github.com/team/repo.git/", "", "https://github.com/team/repo/tree/feature/ui+smoke&fix=1"},
		{"Gitea", "https://gitea.com/team/repo", "", "https://gitea.com/team/repo/src/branch/feature/ui+smoke&fix=1"},
		{"Forgejo", "https://codeberg.org/team/repo", "", "https://codeberg.org/team/repo/src/branch/feature/ui+smoke&fix=1"},
		{"GitLab", "https://gitlab.com/group/subgroup/repo", "", "https://gitlab.com/group/subgroup/repo/-/tree/feature/ui+smoke&fix=1"},
		{"self-hosted Gitea", "https://git.example/forge/team/repo", "https://git.example/forge/team/repo/src/branch/{branch}", "https://git.example/forge/team/repo/src/branch/feature/ui+smoke&fix=1"},
		{"self-hosted GitLab", "https://git.example/group/repo", "https://git.example/group/repo/-/tree/{branch}", "https://git.example/group/repo/-/tree/feature/ui+smoke&fix=1"},
		{"query-based forge", "", "https://git.example/repo/browse?at=refs%2Fheads%2F{branch}&view=source", "https://git.example/repo/browse?at=refs%2Fheads%2Ffeature%2Fui%2Bsmoke%26fix%3D1&view=source"},
		{"unknown forge", "https://git.example/team/repo", "", ""},
		{"no repository", "", "", ""},
		{"lookalike host", "https://github.com.example/team/repo", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := Project{RepositoryURL: tc.repository, BranchURLTemplate: tc.template}
			if got := p.BranchURL("feature/ui+smoke&fix=1"); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
	p := Project{BranchURLTemplate: "https://git.example/repo/tree/{branch}"}
	branch := "feature/with space#percent%unicode-ø"
	u, err := url.Parse(p.BranchURL(branch))
	if err != nil || u.Path != "/repo/tree/"+branch || u.Fragment != "" || u.RawQuery != "" {
		t.Fatalf("branch was not preserved: %v %v", u, err)
	}
}

func TestValidateBranchURLTemplate(t *testing.T) {
	for _, s := range []string{
		"javascript:alert('{branch}')", "/tree/{branch}", "https://user:secret@git.example/tree/{branch}",
		"https://{branch}.example/repo", "https://git.example/repo#{branch}",
		"https://git.example/repo/tree/main", "https://git.example/{branch}/{branch}",
		"https://git.example/{unknown}/{branch}",
	} {
		p := NewProject()
		p.Slug, p.Name, p.BranchURLTemplate = "sample", "Sample", s
		if p.Validate() == nil {
			t.Errorf("accepted invalid template %q", s)
		}
		if p.BranchURL("main") != "" {
			t.Errorf("rendered invalid template %q", s)
		}
	}
}

// FuzzBranchURL checks that no branch name can move the rendered link to another origin or scheme.
func FuzzBranchURL(f *testing.F) {
	f.Add("https://github.com/team/repo.git/", "", "feature/ui+smoke&fix=1")
	f.Add("https://gitlab.com/group/repo", "", "a/../../b")
	f.Add("https://codeberg.org/team/repo", "", "main")
	f.Add("https://git.example/team/repo", "", "main")
	f.Add("not a URL", "", "main")
	f.Add("", "https://git.example/{branch}", "")
	f.Add("", "https://git.example/no-placeholder", "main")
	// Escaping the branch can grow the link beyond the template's 2048-byte input limit.
	f.Add("", "https://git.example/"+strings.Repeat("a", 2000)+"/{branch}", strings.Repeat("ø", 10))
	f.Add("", "https://git.example/repo/tree/{branch}", "feature/with space#percent%unicode-ø")
	f.Add("", "https://git.example/repo/browse?at=refs%2Fheads%2F{branch}&view=source", "x&y=z#f")
	f.Add("", "https://git.example/{branch}", "//evil.example/@x?y")
	f.Fuzz(func(t *testing.T, repository, template, branch string) {
		got := Project{RepositoryURL: repository, BranchURLTemplate: template}.BranchURL(branch)
		if got == "" {
			// A template the project form accepts must link every valid branch.
			if template != "" && validateBranchURLTemplate(template) == nil && ValidBranch(branch) {
				t.Fatalf("accepted template %q rendered nothing for branch %q", template, branch)
			}
			return
		}
		base, err := url.Parse(template)
		if template == "" {
			base, err = url.Parse(repository)
		}
		if err != nil {
			t.Fatalf("rendered %q from an unparsable base", got)
		}
		u, err := url.Parse(got)
		if err != nil || u.User != nil || u.Host == "" || u.Host != base.Host ||
			u.Scheme != base.Scheme || (u.Scheme != "http" && u.Scheme != "https") {
			t.Fatalf("branch %q turned %q into %q", branch, base, got)
		}
	})
}
