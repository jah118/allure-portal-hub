package model

import (
	"errors"
	"net/url"
	"strings"
)

// branchPlaceholder marks where a branch URL template takes the branch name.
const branchPlaceholder = "{branch}"

func validateBranchURLTemplate(s string) error {
	if s == "" {
		return nil
	}
	u, err := url.Parse(s)
	if err != nil || ValidateURL(s) != nil || strings.Count(s, branchPlaceholder) != 1 ||
		strings.ContainsAny(strings.ReplaceAll(s, branchPlaceholder, ""), "{}") ||
		(!strings.Contains(u.Path, branchPlaceholder) && !strings.Contains(u.RawQuery, branchPlaceholder)) {
		return errors.New("branch URL template must be an absolute http(s) URL without credentials, with {branch} once in its path or query")
	}
	return nil
}

// BranchURL uses explicit settings for self-hosted forges; hostnames alone cannot identify them.
func (p Project) BranchURL(branch string) string {
	if !ValidBranch(branch) {
		return ""
	}
	s := p.BranchURLTemplate
	if s == "" {
		u, err := url.Parse(p.RepositoryURL)
		if err != nil || ValidateURL(p.RepositoryURL) != nil {
			return ""
		}
		u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), ".git")
		u.RawPath, u.RawQuery, u.Fragment = "", "", ""
		var suffix string
		switch strings.ToLower(u.Hostname()) {
		case "github.com":
			suffix = "/tree/{branch}"
		case "gitea.com", "codeberg.org":
			suffix = "/src/branch/{branch}"
		case "gitlab.com":
			suffix = "/-/tree/{branch}"
		default:
			return ""
		}
		s = u.String() + suffix
	}
	if validateBranchURLTemplate(s) != nil {
		return ""
	}
	u, _ := url.Parse(s)
	if strings.Contains(u.RawQuery, branchPlaceholder) {
		return strings.ReplaceAll(s, branchPlaceholder, url.QueryEscape(branch))
	}
	parts := strings.Split(branch, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.ReplaceAll(s, branchPlaceholder, strings.Join(parts, "/"))
}
