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
	"allure-portal-hub/internal/model"
)

func TestPeopleSaveSessions(t *testing.T) {
	for _, tc := range []struct {
		name, username, role, password string
		enabled, keepSessions          bool
	}{
		{"unchanged", "owner", "admin", "", true, true},
		{"rename", "renamed", "admin", "", true, true},
		{"reset password", "owner", "admin", "another secure password", true, false},
		{"change role", "owner", "developer", "", true, false},
		{"disable", "owner", "admin", "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _, u := testHub(t)
			ctx := context.Background()
			u.Role = "admin"
			if err := h.Store.SaveUser(ctx, u, false); err != nil {
				t.Fatal(err)
			}
			other := model.User{ID: model.ID(), Username: "other", PasswordHash: u.PasswordHash, Role: "admin", Enabled: true}
			if err := h.Store.SaveUser(ctx, other, true); err != nil {
				t.Fatal(err)
			}
			for token, id := range map[string]string{"browser": u.ID, "other-device": u.ID, "other-user": other.ID} {
				if err := h.Store.AddSession(ctx, auth.Hash(token), id, "csrf", time.Now().Add(time.Hour)); err != nil {
					t.Fatal(err)
				}
			}
			portal := h.Portal()
			do := func(method, path, body, token string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(method, h.Config.BaseURL+path, strings.NewReader(body))
				r.AddCookie(&http.Cookie{Name: "allure-portal-hub_session", Value: token})
				r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				r.Header.Set("Origin", h.Config.BaseURL)
				w := httptest.NewRecorder()
				portal.ServeHTTP(w, r)
				return w
			}
			if w := do("GET", "/admin", "", "browser"); w.Code != 200 || !strings.Contains(w.Body.String(), `action="/admin/users/`+u.ID+`"`) {
				t.Fatalf("People form missing: %d %s", w.Code, w.Body)
			}
			form := url.Values{"csrf": {"csrf"}, "username": {tc.username}, "role": {tc.role}, "password": {tc.password}}
			if tc.enabled {
				form.Set("enabled", "on")
			}
			if w := do("POST", "/admin/users/"+u.ID, form.Encode(), "browser"); w.Code != 303 || w.Header().Get("Location") != "/admin" {
				t.Fatalf("save failed: %d %s", w.Code, w.Body)
			}
			wantPage, wantSession := 303, 401
			if tc.keepSessions {
				wantPage, wantSession = 200, 200
			}
			if w := do("GET", "/admin", "", "browser"); w.Code != wantPage {
				t.Errorf("admin page after save: got %d, want %d (redirect %q)", w.Code, wantPage, w.Header().Get("Location"))
			}
			for _, token := range []string{"browser", "other-device", "other-user"} {
				want := wantSession
				if token == "other-user" {
					want = 200
				}
				if w := do("GET", "/api/v1/session", "", token); w.Code != want {
					t.Errorf("%s session after save: got %d, want %d", token, w.Code, want)
				}
			}
			saved, err := h.Store.User(ctx, u.ID)
			if err != nil || saved.Username != tc.username || saved.Role != tc.role || saved.Enabled != tc.enabled {
				t.Fatalf("account settings not saved: %+v %v", saved, err)
			}
			password := tc.password
			if password == "" {
				password = "correct horse battery"
			}
			if !auth.CheckPassword(saved.PasswordHash, password) {
				t.Fatal("saved password does not match")
			}
		})
	}
}
