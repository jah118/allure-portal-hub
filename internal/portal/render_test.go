package portal

import (
	"bytes"
	"html"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"allure-portal-hub/internal/config"
	"allure-portal-hub/internal/model"
)

func TestRenderedBranchLinksKeepOriginalBranch(t *testing.T) {
	for _, branch := range []string{"feature/ui-smoke", "feature/plus+and&equals=1"} {
		t.Run(branch, func(t *testing.T) {
			var rendered bytes.Buffer
			data := page{
				Project:       model.Project{Slug: "sample", RepositoryURL: "https://github.com/team/repo"},
				Branch:        branch,
				HasLatest:     true,
				Before:        21,
				CurrentBefore: 42,
				Runs:          []model.Run{{ID: "report-one", Branch: branch, State: model.StateReady}},
			}
			if err := renderView(&rendered, "project", data); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(rendered.String(), ">View branch ↗</a>") {
				t.Fatal("missing forge branch link")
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
			Project:         p,
			Session:         model.Session{User: u},
			Branch:          "main",
			CanDeleteBranch: true,
			Tokens:          []model.Token{{ID: "token", Name: "steno"}},
			Runs: []model.Run{
				{ID: "report", State: model.StateReady},
				{ID: "pending", State: model.StateDeleting},
			},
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
		if strings.Contains(rendered.String(), "/reports/pending/delete") {
			t.Error("pending deletion still offers Delete")
		}
		if count != want {
			t.Errorf("%s: got %d destructive forms, want %d", view, count, want)
		}
	}
}

func TestEditPagePublishingSetting(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		var rendered bytes.Buffer
		data := page{Session: model.Session{User: model.User{ID: "owner"}}, Project: model.Project{Enabled: enabled}}
		if err := renderView(&rendered, "edit", data); err != nil {
			t.Fatal(err)
		}
		input := regexp.MustCompile(`<input [^>]*name="enabled"[^>]*>`).FindString(rendered.String())
		if !strings.Contains(input, `aria-describedby="publishing-help"`) || !strings.Contains(rendered.String(), `id="publishing-help"`) {
			t.Error("publishing checkbox must point to its help text")
		}
		if strings.Contains(input, "checked") != enabled {
			t.Errorf("enabled=%t, got %s", enabled, input)
		}
	}
}

func TestCIGuidePinsThisRelease(t *testing.T) {
	for version, pinned := range map[string]string{
		"v1.2.3":      "v1.2.3",
		"v1.3.0-rc.1": "v1.3.0-rc.1",
		// Source builds have no published action or image.
		"dev": "VERSION",
		"v0.7.1-0.20261224094854-a67f33fa4927+dirty": "VERSION",
	} {
		var rendered bytes.Buffer
		if err := renderView(&rendered, "edit", page{CI: newCIGuide(model.Project{}, version)}); err != nil {
			t.Fatal(err)
		}
		got := html.UnescapeString(rendered.String())
		for _, want := range []string{
			"github.actor != 'dependabot[bot]'",
			"github.event.pull_request.head.repo.full_name == github.repository",
			"with the Allure CLI and optional PR comments",
			"The token contains the report address",
			"Publishing can print report links in logs",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: missing CI guidance %q", version, want)
			}
		}
		for _, publisher := range []string{
			"uses: jah118/allure-portal-hub@",
			"uses: https://github.com/jah118/allure-portal-hub@",
			"name: ghcr.io/jah118/allure-portal-hub-ci:",
			"image: ghcr.io/jah118/allure-portal-hub-ci:",
		} {
			if !strings.Contains(got, publisher+pinned+"\n") {
				t.Errorf("%s: no step with %s%s", version, publisher, pinned)
			}
		}
		if strings.Contains(got, "Replace <code>VERSION</code>") != (pinned == "VERSION") {
			t.Errorf("%s: wrong hint about the version", version)
		}
	}
}

func TestCIGuideSelectsTheProjectsForge(t *testing.T) {
	for _, tc := range []struct{ repository, branches, want string }{
		{"", "", "github"},
		{"https://github.com/team/app", "", "github"},
		{"https://gitlab.com/team/app", "", "gitlab"},
		{"https://codeberg.org/team/app", "", "gitea"},
		{"https://git.example/team/app", "https://git.example/team/app/-/tree/{branch}", "gitlab"},
		{"https://git.example/team/app", "https://git.example/team/app/src/branch/{branch}", "gitea"},
	} {
		var selected []string
		for _, ci := range newCIGuide(model.Project{RepositoryURL: tc.repository, BranchURLTemplate: tc.branches}, "dev").Systems {
			if ci.Selected {
				selected = append(selected, ci.ID)
			}
		}
		if len(selected) != 1 || selected[0] != tc.want {
			t.Errorf("%s %s: selected %v, want %s", tc.repository, tc.branches, selected, tc.want)
		}
	}
}

// The catalog labels drive what people believe about a run, so every state maps to a fixed label.
func TestReportLabels(t *testing.T) {
	failed := model.Summary{Failed: 1, Total: 1}
	for _, tc := range []struct {
		run           model.Run
		status, label string
	}{
		{model.Run{State: model.StateReady, Summary: failed}, "failures", "failures"},
		{model.Run{State: model.StateReady, Summary: model.Summary{Passed: 1, Total: 1}}, "passed", "passed"},
		// A draft's partial summary must not look like a finished result.
		{model.Run{State: model.StateDraft, Summary: failed}, model.StateDraft, "Uploading"},
		{model.Run{State: model.StateCompleting}, model.StateCompleting, "Confirming publication"},
		{model.Run{State: model.StateFailed}, model.StateFailed, "Publication failed"},
		{model.Run{State: model.StateExpired}, model.StateExpired, "Expired"},
		{model.Run{State: model.StateDeleted}, model.StateDeleted, "Deleted"},
		{model.Run{State: model.StateDeleting}, model.StateDeleting, "Deleting"},
		{model.Run{State: "future-state"}, "future-state", "future-state"},
	} {
		if got := reportStatus(tc.run); got != tc.status {
			t.Errorf("reportStatus(%s) = %q, want %q", tc.run.State, got, tc.status)
		}
		if got := publicationLabel(tc.run); got != tc.label {
			t.Errorf("publicationLabel(%s) = %q, want %q", tc.run.State, got, tc.label)
		}
	}

	now := time.Now()
	fresh := model.Run{State: model.StateDraft, UpdatedAt: now.Unix()}
	idle := model.Run{State: model.StateDraft, UpdatedAt: now.Add(-2 * time.Hour).Unix()}
	if note := publicationNote(fresh); !strings.Contains(note, "Waiting for CI") {
		t.Errorf("fresh draft note: %q", note)
	}
	if note := publicationNote(idle); !strings.Contains(note, "over an hour") {
		t.Errorf("idle draft note: %q", note)
	}
	idle.PublicationError = "Storage said no"
	if note := publicationNote(idle); note != "Storage said no" {
		t.Errorf("a recorded error must win: %q", note)
	}

	short := templateFuncs["short"].(func(string) string)
	for in, want := range map[string]string{"0123456789": "0123456789", "0123456789a": "0123456789", "abc": "abc"} {
		if got := short(in); got != want {
			t.Errorf("short(%q) = %q, want %q", in, got, want)
		}
	}
	date := templateFuncs["date"].(func(int64) string)
	if date(0) != "Never" || date(86400) != "02 Jan 1970 · 00:00 UTC" {
		t.Errorf("date: %q %q", date(0), date(86400))
	}
}

func TestEmptyProjectNavigation(t *testing.T) {
	data := page{Project: model.Project{Slug: "sample", OwnerID: "owner"}, Branch: "missing"}
	data.Session.User.ID = "owner"
	var b bytes.Buffer
	if err := renderView(&b, "project", data); err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{"data-latest", "/branches/delete", "<table>", "Set up CI"} {
		if strings.Contains(b.String(), unwanted) {
			t.Errorf("empty history contains %q", unwanted)
		}
	}
	for _, want := range []string{"CI publishing is paused", "Show all branches"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("empty history missing %q", want)
		}
	}
}

func TestHomeEmptyStates(t *testing.T) {
	for _, tc := range []struct {
		data page
		want string
	}{
		{page{Query: "missing"}, "Clear search"},
		{page{Projects: []projectCard{{Project: model.Project{Enabled: true, DefaultBranch: "develop"}}}}, "No published report on"},
		{page{Projects: []projectCard{{Project: model.Project{DefaultBranch: "develop"}}}}, "No published report on"},
		{page{}, "No projects yet"},
		{page{Projects: []projectCard{{Project: model.Project{Slug: "sample"}}}}, "Publishing paused"},
		{page{Projects: []projectCard{{Latest: &model.Run{State: model.StateReady}}}}, "Publishing paused"},
	} {
		var b bytes.Buffer
		if err := renderView(&b, "home", tc.data); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(b.String(), tc.want) || strings.Contains(b.String(), "connect a CI pipeline") || strings.Contains(b.String(), "Connect your CI pipeline") {
			t.Errorf("expected %q without CI setup instructions", tc.want)
		}
	}
}

func TestPortalStylesheetVersion(t *testing.T) {
	var b bytes.Buffer
	if err := renderView(&b, "home", page{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), `href="/style.css?v=`+styleVersion+`"`) {
		t.Error("portal layout must request the current stylesheet")
	}
}

func TestFooterVersion(t *testing.T) {
	for version, want := range map[string]string{
		"v1.2.3": "<footer><span>Allure Portal Hub v1.2.3</span>",
		"":       "<footer><span>Allure Portal Hub</span>",
	} {
		p := &Portal{config: &config.Config{Version: version}}
		w := httptest.NewRecorder()
		p.loginPage(w, httptest.NewRequest("GET", "/login", nil))
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("version %q: page is missing %s", version, want)
		}
	}
}

func TestResultCounts(t *testing.T) {
	passed := &model.Run{State: model.StateReady, Branch: "main", Summary: model.Summary{Passed: 1, Total: 1}}
	var b bytes.Buffer
	if err := renderView(&b, "home", page{Projects: []projectCard{{Project: model.Project{Enabled: true}, Latest: passed}}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "1 <small>test</small>") || strings.Contains(b.String(), `class="failures"`) {
		t.Error("a passing single test must use the singular and no failure color")
	}
	b.Reset()
	failed := *passed
	failed.Summary = model.Summary{Failed: 1, Total: 1}
	if err := renderView(&b, "project", page{Project: model.Project{Slug: "app"}, Branch: "main", Runs: []model.Run{failed}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), `class="failures"`) || strings.Contains(b.String(), "Filter reports") {
		t.Error("failures need the failure color, and a filtered history needs no filter links")
	}
	b.Reset()
	if err := renderView(&b, "project", page{Project: model.Project{Slug: "app"}, Runs: []model.Run{failed}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), `href="/p/app?branch=main" aria-label="Filter reports for branch main">Filter reports</a>`) {
		t.Error("unfiltered history must link each branch to its reports")
	}
}
