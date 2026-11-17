package hub

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"allure-portal-hub/internal/auth"
)

func TestManagementFormErrorsKeepHTMLAndSubmittedValues(t *testing.T) {
	h, f, u := testHub(t)
	u.Role = "admin"
	if err := h.Store.SaveUser(context.Background(), u, false); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.AddSession(context.Background(), auth.Hash("form-session"), u.ID, "csrf", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, path string
		form       url.Values
		status     int
		want       []string
	}{
		{"duplicate project", "/admin/projects", url.Values{"slug": {"one"}, "name": {"My submitted project"}, "defaultBranch": {"feature/test"}, "enabled": {"on"}}, 409,
			[]string{`action="/admin/projects"`, `value="one"`, `value="My submitted project"`, `value="feature/test"`, "project slug is already in use"}},
		{"project validation", "/admin/projects/one", url.Values{"slug": {"ignored"}, "name": {"Updated project name"}, "defaultBranch": {" main"}, "enabled": {"on"}}, 400,
			[]string{`action="/admin/projects/one"`, `value="Updated project name"`, `value=" main"`, "main branch must contain"}},
		{"create person", "/admin/users", url.Values{"username": {"owner"}, "password": {"private password not echoed"}, "role": {"admin"}, "enabled": {"on"}}, 409,
			[]string{`action="/admin/users"`, `name="username" value="owner"`, "username is already in use"}},
		{"update person", "/admin/users/" + u.ID, url.Values{"username": {"invalid username"}, "role": {"admin"}, "enabled": {"on"}}, 400,
			[]string{`value="invalid username"`, "invalid username or role"}},
		{"token outage", "/admin/projects/one/tokens", url.Values{"name": {"Preserved credential name"}}, 502,
			[]string{`value="Preserved credential name"`, "report storage unavailable"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.outage = tc.name == "token outage"
			defer func() { f.outage = false }()
			tc.form.Set("csrf", "csrf")
			r := httptest.NewRequest(http.MethodPost, h.Config.BaseURL+tc.path, strings.NewReader(tc.form.Encode()))
			r.AddCookie(&http.Cookie{Name: "allure-portal-hub_session", Value: "form-session"})
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("Origin", h.Config.BaseURL)
			w := httptest.NewRecorder()
			h.Portal().ServeHTTP(w, r)
			if w.Code != tc.status || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
				t.Fatalf("expected HTML error %d, got %d %s", tc.status, w.Code, w.Body)
			}
			for _, want := range append(tc.want, `role="alert"`) {
				if !strings.Contains(w.Body.String(), want) {
					t.Errorf("missing %q", want)
				}
			}
			if strings.Contains(w.Body.String(), "private password not echoed") {
				t.Fatal("password was echoed into the error page")
			}
			if tc.name == "duplicate project" && strings.Contains(w.Body.String(), `action="/admin/projects/one/tokens"`) {
				t.Fatal("create error exposed an existing project's settings")
			}
		})
	}
	w := request(h.Portal(), "POST", "/api/v1/admin/projects", "", []byte(`{}`))
	if w.Code != 401 || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Fatal("JSON errors changed", w.Code)
	}
}

func TestFormErrorsDoNotExposeAnotherOwnersSettings(t *testing.T) {
	h, _, u := testHub(t)
	if err := h.Store.AddSession(context.Background(), auth.Hash("form-session"), u.ID, "csrf", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/admin/users", strings.NewReader("csrf=csrf&username=someone"))
	r.AddCookie(&http.Cookie{Name: "allure-portal-hub_session", Value: "form-session"})
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.Portal().ServeHTTP(w, r)
	if w.Code != 403 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") || strings.Contains(w.Body.String(), `class="panel user-row"`) {
		t.Fatal("form authorization failure rendered protected controls", w.Code)
	}
}
