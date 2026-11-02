package portal

import (
	"bytes"
	"html"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"allure-portal-hub/internal/model"
)

func TestRenderedBranchLinksKeepOriginalBranch(t *testing.T) {
	for _, branch := range []string{"feature/ui-smoke", "feature/plus+and&equals=1"} {
		t.Run(branch, func(t *testing.T) {
			var rendered bytes.Buffer
			data := page{
				Project: model.Project{Slug: "sample", RepositoryURL: "https://github.com/team/repo"},
				Branch:  branch,
				Before:  21,
				Runs:    []model.Run{{ID: "report-one", Branch: branch, State: model.StateReady}},
			}
			if err := renderView(&rendered, "project", data); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(rendered.String(), ">View branch ↗</a>") || !strings.Contains(rendered.String(), ">Filter reports</a>") {
				t.Fatal("branch navigation and report filtering must have separate labels")
			}
			seen := map[string]bool{}
			for _, match := range regexp.MustCompile(`(?:href|data-latest)="([^"]+)"`).FindAllStringSubmatch(rendered.String(), -1) {
				u, err := url.Parse(html.UnescapeString(match[1]))
				if err != nil {
					t.Fatal(err)
				}
				if !u.Query().Has("branch") {
					if u.Host == "github.com" && strings.HasPrefix(u.Path, "/team/repo/tree/") {
						if u.Path != "/team/repo/tree/"+branch {
							t.Fatalf("forge link lost branch: %s", u)
						}
						seen["forge"] = true
					}
					continue
				}
				if got := u.Query().Get("branch"); got != branch {
					t.Fatalf("rendered %s decodes to branch %q, want %q", u, got, branch)
				}
				switch {
				case u.Path == "/p/sample/latest":
					seen["latest"] = true
				case u.Path == "/api/v1/projects/sample/latest":
					seen["latest API"] = true
				case u.Path == "/p/sample" && u.Query().Get("before") == "21":
					seen["pagination"] = true
				case u.Path == "/p/sample":
					seen["branch"] = true
				}
			}
			for _, kind := range []string{"branch", "forge", "latest", "latest API", "pagination"} {
				if !seen[kind] {
					t.Errorf("missing rendered %s link", kind)
				}
			}
		})
	}
}

func TestDestructiveFormsRequireConfirmation(t *testing.T) {
	u := model.User{ID: "owner", Role: model.RoleAdmin}
	p := model.Project{Slug: "one", Name: "One", OwnerID: u.ID}
	for view, want := range map[string]int{"edit": 3, "project": 2} {
		var rendered bytes.Buffer
		data := page{
			Project: p,
			Session: model.Session{User: u},
			Branch:  "main",
			Tokens:  []model.Token{{ID: "token", Name: "steno"}},
			Runs:    []model.Run{{ID: "report", State: model.StateReady}},
		}
		if err := renderView(&rendered, view, data); err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, form := range regexp.MustCompile(`<form\b[^>]*>`).FindAllString(rendered.String(), -1) {
			if !regexp.MustCompile(`/(delete|rotate|revoke)"`).MatchString(form) {
				continue
			}
			count++
			if !strings.Contains(form, `data-confirm="`) {
				t.Errorf("destructive form has no confirmation: %s", form)
			}
		}
		if count != want {
			t.Errorf("%s: got %d destructive forms, want %d", view, count, want)
		}
	}
}

func TestEditPageShowsSetupForEachCI(t *testing.T) {
	var rendered bytes.Buffer
	data := page{GiteaSetup: giteaSetup, WoodpeckerSetup: woodpeckerSetup, GitLabSetup: gitlabSetup}
	if err := renderView(&rendered, "edit", data); err != nil {
		t.Fatal(err)
	}
	got := html.UnescapeString(rendered.String())
	for _, setup := range []string{giteaSetup, woodpeckerSetup, gitlabSetup} {
		if !strings.Contains(got, setup) {
			t.Errorf("edit page is missing setup snippet:\n%s", setup)
		}
	}
	if strings.Contains(got, "GITEA_TOKEN") {
		t.Error("edit page still names the old comment token")
	}
}
