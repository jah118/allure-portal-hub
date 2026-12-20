package hub

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"allure-portal-hub/internal/auth"
	"allure-portal-hub/internal/model"
)

var tokenInPage = regexp.MustCompile(`ars1\.[A-Za-z0-9_.-]+`)

func addAdmin(t *testing.T, h *Hub) model.User {
	t.Helper()
	admin := model.User{ID: model.ID(), Username: "root", PasswordHash: "hash", Role: model.RoleAdmin, Enabled: true}
	if err := h.Store.SaveUser(context.Background(), admin, true); err != nil {
		t.Fatal(err)
	}
	return admin
}

// form posts a browser form to the portal, optionally signed in with a session whose CSRF token is "csrf".
func form(h http.Handler, path, sessionToken, body string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if sessionToken != "" {
		r.AddCookie(&http.Cookie{Name: "allure-portal-hub_session", Value: sessionToken})
	}
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAnonymousProjectCreation(t *testing.T) {
	h, _, developer := testHub(t)
	ctx := context.Background()
	admin := addAdmin(t, h)
	portal := h.Portal()
	body := "name=Open&slug=open&defaultBranch=main&ownerId=someone"

	if w := form(portal, "/projects", "", body); w.Code != 401 {
		t.Fatalf("flag off accepted anonymous creation: %d", w.Code)
	}
	if w := request(portal, "GET", "/projects/new", "", nil); w.Code != 404 {
		t.Fatalf("flag off showed the open form: %d", w.Code)
	}

	h.Config.AnonymousProjects = true
	if w := request(portal, "GET", "/", "", nil); !strings.Contains(w.Body.String(), `href="/projects/new"`) {
		t.Fatal("home does not offer open creation")
	}
	if w := request(portal, "GET", "/projects/new", "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `action="/projects"`) {
		t.Fatalf("open form: %d", w.Code)
	}
	if w := form(portal, "/projects", "", body, "Sec-Fetch-Site", "cross-site"); w.Code != 403 {
		t.Fatalf("cross-origin creation: %d", w.Code)
	}
	if w := form(portal, "/projects", "", "name=Bad&slug=Not+Valid&defaultBranch=main"); w.Code != 400 {
		t.Fatalf("invalid slug: %d", w.Code)
	}
	w := form(portal, "/projects", "", body)
	token := tokenInPage.FindString(w.Body.String())
	if w.Code != 200 || token == "" {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	project, err := h.Store.Project(ctx, "open")
	if err != nil || project.OwnerID != admin.ID || !project.Enabled || !project.Anonymous {
		t.Fatalf("project not owned by the administrator: %+v %v", project, err)
	}
	if scoped, err := h.Store.TokenProject(ctx, auth.Hash(token)); err != nil || scoped.Slug != "open" {
		t.Fatalf("token does not publish to the new project: %v", err)
	}
	if w := form(portal, "/projects", "", body); w.Code != 409 {
		t.Fatalf("slug taken twice: %d", w.Code)
	}
	// Management stays closed.
	if w := form(portal, "/admin/projects/open/tokens", "", "name=more"); w.Code != 401 {
		t.Fatalf("anonymous token creation: %d", w.Code)
	}

	// The project is shown as unclaimed and still accepts the shared token.
	if w := request(portal, "GET", "/p/open", "", nil); !strings.Contains(w.Body.String(), "Created without an account") {
		t.Fatal("project page does not say the project is unclaimed")
	}
	h.Config.AutoCreateProjects = true
	shared := "shared-secret"
	if err := h.Store.SetSetting(ctx, "shared_token", auth.Hash(shared)); err != nil {
		t.Fatal(err)
	}
	if w := request(h.Reports(), "POST", "/api/reports", shared, []byte(`{"reportUuid":"uuid-ci","repo":"Open","branch":"main"}`)); w.Code != 200 {
		t.Fatalf("shared token rejected by an unclaimed project: %d", w.Code)
	}

	// Only a manager adopts it, in one step, and becomes its owner.
	second := model.User{ID: model.ID(), Username: "second", PasswordHash: "hash", Role: model.RoleAdmin, Enabled: true}
	if err := h.Store.SaveUser(ctx, second, true); err != nil {
		t.Fatal(err)
	}
	for name, id := range map[string]string{"second": second.ID, "developer": developer.ID} {
		if err := h.Store.AddSession(ctx, auth.Hash(name), id, "csrf", time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if w := form(portal, "/admin/projects/open/adopt", "developer", "csrf=csrf"); w.Code != 403 {
		t.Fatalf("developer adopted an unclaimed project: %d", w.Code)
	}
	r := httptest.NewRequest("GET", "/admin/projects/open", nil)
	r.AddCookie(&http.Cookie{Name: "allure-portal-hub_session", Value: "second"})
	w = httptest.NewRecorder()
	portal.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), `action="/admin/projects/open/adopt"`) {
		t.Fatal("settings page does not offer adoption")
	}
	if w := form(portal, "/admin/projects/open/adopt", "second", "csrf=csrf"); w.Code != 303 {
		t.Fatalf("adopt: %d %s", w.Code, w.Body)
	}
	project, _ = h.Store.Project(ctx, "open")
	if project.Anonymous || project.OwnerID != second.ID {
		t.Fatalf("adoption did not claim the project: %+v", project)
	}
	if w := form(portal, "/admin/projects/open/adopt", "second", "csrf=csrf"); w.Code != 409 {
		t.Fatalf("claimed project adopted again: %d", w.Code)
	}
	if w := form(portal, "/admin/projects/one/adopt", "second", "csrf=csrf"); w.Code != 409 {
		t.Fatalf("owned project taken over through adoption: %d", w.Code)
	}
	if w := request(portal, "GET", "/p/open", "", nil); !strings.Contains(w.Body.String(), "Owned by second") {
		t.Fatal("adopted project still shown as unclaimed")
	}
}

// A visitor who is slow to send the open form must not hold the publishing lock.
func TestSlowOpenProjectFormDoesNotHoldPublishingLock(t *testing.T) {
	h, _, _ := testHub(t)
	addAdmin(t, h)
	h.Config.AnonymousProjects = true
	body, send := io.Pipe()
	r := httptest.NewRequest("POST", "/projects", body)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.Portal().ServeHTTP(w, r)
	}()
	if _, err := send.Write([]byte("name=Slow&")); err != nil { // the handler is now reading the form
		t.Fatal(err)
	}
	locked := make(chan struct{})
	go func() {
		defer close(locked)
		h.Publication.Exclusive()()
	}()
	select {
	case <-locked:
	case <-time.After(5 * time.Second):
		t.Fatal("an unfinished open form held the publishing lock")
	}
	if _, err := send.Write([]byte("slug=slow&defaultBranch=main")); err != nil {
		t.Fatal(err)
	}
	_ = send.Close()
	<-done
	if w.Code != http.StatusOK {
		t.Fatalf("slow open form: %d %s", w.Code, w.Body)
	}
}

func TestSharedTokenCreatesProjects(t *testing.T) {
	h, f, developer := testHub(t)
	ctx := context.Background()
	admin := addAdmin(t, h)
	for name, id := range map[string]string{"admin": admin.ID, "developer": developer.ID} {
		if err := h.Store.AddSession(ctx, auth.Hash(name), id, "csrf", time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	portal, reports := h.Portal(), h.Reports()

	if w := form(portal, "/admin/shared-token", "admin", "csrf=csrf"); w.Code != 404 {
		t.Fatalf("flag off issued a shared token: %d", w.Code)
	}
	h.Config.AutoCreateProjects = true
	if w := form(portal, "/admin/shared-token", "developer", "csrf=csrf"); w.Code != 403 {
		t.Fatalf("developer issued a shared token: %d", w.Code)
	}
	shared := tokenInPage.FindString(form(portal, "/admin/shared-token", "admin", "csrf=csrf").Body.String())
	if shared == "" {
		t.Fatal("no shared token shown")
	}

	newReport := func(token, id, repo string) int {
		return request(reports, "POST", "/api/reports", token, []byte(`{"reportUuid":"`+id+`","repo":"`+repo+`","branch":"main"}`)).Code
	}
	if code := newReport(shared, "uuid-new", "Team/New App"); code != 200 {
		t.Fatalf("auto-create: %d", code)
	}
	project, err := h.Store.Project(ctx, "team-new-app")
	if err != nil || project.OwnerID != admin.ID || project.Name != "Team/New App" || !project.Anonymous || f.repo["uuid-new"] != "team-new-app" {
		t.Fatalf("project not created for the repository: %+v %v", project, err)
	}
	if w := request(reports, "PUT", "/api/reports/uuid-new/files?path=index.html", shared, []byte("report")); w.Code != 200 {
		t.Fatalf("shared upload: %d %s", w.Code, w.Body)
	}
	if w := request(reports, "POST", "/api/reports/uuid-new/complete", shared, []byte(`{"historyPoint":{}}`)); w.Code != 200 {
		t.Fatalf("shared completion: %d %s", w.Code, w.Body)
	}
	if w := request(reports, "GET", "/api/history?repo=Team/New%20App", shared, nil); w.Code != 200 || f.historyRepo != "team-new-app" {
		t.Fatalf("shared history: %d %q", w.Code, f.historyRepo)
	}
	if code := newReport(shared, "uuid-none", "///"); code != 400 {
		t.Fatalf("repository without a slug: %d", code)
	}
	// Repository names up to 200 bytes become the project name; longer ones fall back to the slug.
	for _, tc := range []struct{ id, repo, name string }{
		{"uuid-200", strings.Repeat("c", 200), strings.Repeat("c", 200)},
		{"uuid-201", strings.Repeat("d", 201), strings.Repeat("d", 63)},
	} {
		if code := newReport(shared, tc.id, tc.repo); code != 200 {
			t.Fatalf("long repository %d bytes: %d", len(tc.repo), code)
		}
		p, err := h.Store.Project(ctx, tc.name[:63])
		if err != nil {
			t.Fatalf("project for %d-byte repository: %v", len(tc.repo), err)
		}
		if p.Name != tc.name {
			t.Fatalf("project for %d-byte repository: %q", len(tc.repo), p.Name)
		}
	}
	// Project tokens stay scoped.
	two := credential(t, h, "two")
	if w := request(reports, "PUT", "/api/reports/uuid-new/files?path=x.html", two, []byte("steal")); w.Code != 404 {
		t.Fatalf("project token reached another project: %d", w.Code)
	}
	// The shared token publishes to existing projects, but not disabled ones.
	if code := newReport(shared, "uuid-one", "one"); code != 200 {
		t.Fatalf("shared publish to existing project: %d", code)
	}
	one, _ := h.Store.Project(ctx, "one")
	one.Enabled = false
	if err := h.Store.SaveProject(ctx, one, false); err != nil {
		t.Fatal(err)
	}
	if code := newReport(shared, "uuid-off", "one"); code != 403 {
		t.Fatalf("shared publish to disabled project: %d", code)
	}
	if w := request(reports, "PUT", "/api/reports/uuid-one/files?path=index.html", shared, []byte("late")); w.Code != 404 {
		t.Fatalf("shared upload to disabled project: %d", w.Code)
	}
	if w := request(reports, "GET", "/api/history?repo=one", shared, nil); w.Code != 403 {
		t.Fatalf("shared history of disabled project: %d", w.Code)
	}

	h.Config.AutoCreateProjects = false
	if code := newReport(shared, "uuid-flag", "another"); code != 401 {
		t.Fatalf("flag off accepted the shared token: %d", code)
	}
	h.Config.AutoCreateProjects = true
	if w := form(portal, "/admin/shared-token/revoke", "admin", "csrf=csrf"); w.Code != 303 {
		t.Fatalf("revoke: %d", w.Code)
	}
	if code := newReport(shared, "uuid-revoked", "another"); code != 401 {
		t.Fatalf("revoked shared token accepted: %d", code)
	}
	if _, err := h.Store.Project(ctx, "another"); err == nil {
		t.Fatal("rejected request created a project")
	}
}
