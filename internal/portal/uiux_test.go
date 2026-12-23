package portal

import (
	"allure-portal-hub/internal/config"
	"allure-portal-hub/internal/model"
	"allure-portal-hub/internal/store"
	"bytes"
	"context"
	"fmt"
	"html"
	"net/http/httptest"
	"net/url"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoginReturnPath(t *testing.T) {
	for _, raw := range []string{"", "https://evil.example/admin", "//evil.example/admin", "/other", "/admin\\evil", "/admin\r\nLocation: evil",
		"/admin%2F..%2Fother", "/admin/%2e%2e/other", "/admin/../other", "/%61dmin"} {
		if got := loginReturnPath(raw); got != "/admin" {
			t.Fatalf("unsafe redirect %q: %q", raw, got)
		}
	}
	for _, target := range []string{"/admin", "/admin/projects/sample?tab=settings", "/admin/projects/a%20b"} {
		if got := loginReturnPath(target); got != target {
			t.Fatal(got)
		}
	}
}

// FuzzLoginReturnPath checks the redirect before and after resolving it against the portal origin.
func FuzzLoginReturnPath(f *testing.F) {
	for _, raw := range []string{"/admin/projects/sample?tab=settings", "//evil.example/admin", "/admin\\evil",
		"/admin/..//evil", "/admin%2F..%2F", "/admin/%2e%2e/other", "/admin/projects/a%20b"} {
		f.Add(raw)
	}
	base, _ := url.Parse("https://portal.example/")
	f.Fuzz(func(t *testing.T, raw string) {
		got := loginReturnPath(raw)
		u, err := url.Parse(got)
		if err != nil || u.Scheme != "" || u.Host != "" || strings.HasPrefix(got, "//") || strings.ContainsAny(got, "\\\r\n\t") {
			t.Fatalf("loginReturnPath(%q) = %q, not a same-origin path", raw, got)
		}
		if r := base.ResolveReference(u); r.Host != base.Host || !inAdmin(r.EscapedPath()) || !inAdmin(path.Clean(r.Path)) {
			t.Fatalf("loginReturnPath(%q) = %q, resolves to %q outside /admin", raw, got, r)
		}
	})
}

func TestHistoryPaginationBoundary(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "portal.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.DB.Close() }()
	u := model.User{ID: "owner", Username: "owner", Role: model.RoleAdmin, Enabled: true, PasswordHash: "test"}
	if err = s.SaveUser(ctx, u, true); err != nil {
		t.Fatal(err)
	}
	project := model.Project{Slug: "sample", Name: "Sample", OwnerID: u.ID, DefaultBranch: "main", Enabled: true}
	if err = s.SaveProject(ctx, project, true); err != nil {
		t.Fatal(err)
	}
	p := &Portal{store: s, config: &config.Config{ReportBaseURL: "http://reports.example"}}
	for i := 1; i <= 101; i++ {
		if _, err = s.Reserve(ctx, model.Run{ID: fmt.Sprintf("run-%d", i), ProjectSlug: "sample", Branch: "main"}); err != nil {
			t.Fatal(err)
		}
		if i < 100 {
			continue
		}
		r := httptest.NewRequest("GET", "/p/sample?branch=main", nil)
		r.SetPathValue("slug", "sample")
		w := httptest.NewRecorder()
		p.renderProject(w, r, "", 0)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		if got := strings.Contains(w.Body.String(), "Older reports →"); got != (i == 101) {
			t.Fatalf("%d reports: older link=%v", i, got)
		}
	}
}

func TestHistoryContextAndCountsRendered(t *testing.T) {
	var b bytes.Buffer
	data := page{Project: model.Project{Slug: "sample", DefaultBranch: "main"}, Session: model.Session{User: model.User{ID: "admin", Role: model.RoleAdmin}}, Branch: "feature/a+b", HasLatest: true, CurrentBefore: 42, Runs: []model.Run{{ID: "run", State: model.StateReady, Summary: model.Summary{Total: 10, Passed: 7, Skipped: 2, Unknown: 1}}}}
	if err := renderView(&b, "project", data); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`name="branch" value="feature/a+b"`, `name="before" value="42"`, "Latest on feature/a+b", "2 skipped", "1 unknown", "Newest reports"} {
		if !strings.Contains(html.UnescapeString(b.String()), want) {
			t.Errorf("missing %s", want)
		}
	}
}
