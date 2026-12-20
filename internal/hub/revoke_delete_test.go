package hub

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"allure-portal-hub/internal/auth"
	"allure-portal-hub/internal/model"
	"allure-portal-hub/internal/store"
)

type portalClient func(method, path, csrf string, body ...string) *httptest.ResponseRecorder

// sessionClient sends JSON portal requests, with an optional body, as u with a session cookie and the given CSRF header.
func sessionClient(t *testing.T, h *Hub, u model.User) portalClient {
	t.Helper()
	if err := h.Store.AddSession(context.Background(), auth.Hash("session-"+u.ID), u.ID, "csrf", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	portal := h.Portal()
	return func(method, path, csrf string, body ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(strings.Join(body, "")))
		r.AddCookie(&http.Cookie{Name: "allure-portal-hub_session", Value: "session-" + u.ID})
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", csrf)
		w := httptest.NewRecorder()
		portal.ServeHTTP(w, r)
		return w
	}
}

// outsiderClient signs in a developer who owns no project.
func outsiderClient(t *testing.T, h *Hub, owner model.User) portalClient {
	t.Helper()
	u := model.User{ID: model.ID(), Username: "outsider", PasswordHash: owner.PasswordHash, Role: model.RoleDeveloper, Enabled: true}
	if err := h.Store.SaveUser(context.Background(), u, true); err != nil {
		t.Fatal(err)
	}
	return sessionClient(t, h, u)
}

// rejected fails unless w is the expected refusal, so an unrelated error cannot pass for it.
func rejected(t *testing.T, name string, w *httptest.ResponseRecorder, status int, reason string) {
	t.Helper()
	if w.Code != status || !strings.Contains(w.Body.String(), reason) {
		t.Fatalf("%s: got %d %s, want %d %q", name, w.Code, w.Body, status, reason)
	}
}

func TestRevokeTokenAPI(t *testing.T) {
	h, _, u := testHub(t)
	ctx := context.Background()
	secret := credential(t, h, "one")
	tokens, err := h.Store.Tokens(ctx, "one")
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/admin/projects/one/tokens/" + tokens[0].ID
	do := sessionClient(t, h, u)
	outsider := outsiderClient(t, h, u)

	for _, tc := range []struct {
		name   string
		send   func() *httptest.ResponseRecorder
		status int
		reason string
	}{
		{"missing CSRF", func() *httptest.ResponseRecorder { return do("DELETE", path, "") }, 403, "invalid CSRF token"},
		// The owner owns both projects; the token must still only be revocable through its own project.
		{"other project", func() *httptest.ResponseRecorder {
			return do("DELETE", "/api/v1/admin/projects/two/tokens/"+tokens[0].ID, "csrf")
		}, 404, "token not found"},
		{"outsider", func() *httptest.ResponseRecorder { return outsider("DELETE", path, "csrf") }, 403, "project owner required"},
	} {
		rejected(t, tc.name, tc.send(), tc.status, tc.reason)
		if _, err := h.Store.TokenProject(ctx, auth.Hash(secret)); err != nil {
			t.Fatalf("%s removed the token: %v", tc.name, err)
		}
	}

	if w := do("DELETE", path, "csrf"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"revoked":true`) {
		t.Fatalf("revoke: %d %s", w.Code, w.Body)
	}
	if _, err := h.Store.TokenProject(ctx, auth.Hash(secret)); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("revoked token still resolves:", err)
	}
	if w := request(h.Reports(), "GET", "/api/history", secret, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token published: %d", w.Code)
	}
	rejected(t, "second revoke", do("DELETE", path, "csrf"), 404, "token not found")
}

func TestDeleteReportAPI(t *testing.T) {
	h, _, u := testHub(t)
	create(t, h, credential(t, h, "one"), "doomed")
	initial := mustRun(t, h, "doomed").State
	path := "/api/v1/admin/projects/one/reports/doomed"
	do := sessionClient(t, h, u)
	outsider := outsiderClient(t, h, u)

	for _, tc := range []struct {
		name   string
		send   func() *httptest.ResponseRecorder
		status int
		reason string
	}{
		{"missing CSRF", func() *httptest.ResponseRecorder { return do("DELETE", path, "") }, 403, "invalid CSRF token"},
		{"other project", func() *httptest.ResponseRecorder {
			return do("DELETE", "/api/v1/admin/projects/two/reports/doomed", "csrf")
		}, 404, "report not found"},
		{"outsider", func() *httptest.ResponseRecorder { return outsider("DELETE", path, "csrf") }, 403, "project owner required"},
	} {
		rejected(t, tc.name, tc.send(), tc.status, tc.reason)
		if state := mustRun(t, h, "doomed").State; state != initial {
			t.Fatalf("%s changed the report from %s to %s", tc.name, initial, state)
		}
	}

	if w := do("DELETE", path, "csrf"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"deleted":true`) {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if run := mustRun(t, h, "doomed"); run.State != model.StateDeleted {
		t.Fatalf("report state after delete: %s", run.State)
	}
	rejected(t, "unknown report", do("DELETE", "/api/v1/admin/projects/one/reports/missing", "csrf"), 404, "report not found")
}

func TestLogoutEndsSession(t *testing.T) {
	h, _, u := testHub(t)
	ctx := context.Background()
	hash := auth.Hash("session-" + u.ID)
	sessionClient(t, h, u)
	// The sign-out button posts a form carrying the CSRF token.
	logout := func(form string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/logout", strings.NewReader(form))
		r.AddCookie(&http.Cookie{Name: "allure-portal-hub_session", Value: "session-" + u.ID})
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.Portal().ServeHTTP(w, r)
		return w
	}

	if w := logout(""); w.Code != http.StatusForbidden {
		t.Fatalf("logout without CSRF: %d", w.Code)
	}
	if _, err := h.Store.Session(ctx, hash); err != nil {
		t.Fatal("logout without CSRF ended the session:", err)
	}
	w := logout("csrf=csrf")
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Set-Cookie"), "Max-Age=0") {
		t.Fatalf("logout: %d %q", w.Code, w.Header().Get("Set-Cookie"))
	}
	if _, err := h.Store.Session(ctx, hash); err == nil {
		t.Fatal("session row survived logout")
	}
}

func TestHealthChecksStorage(t *testing.T) {
	h, f, _ := testHub(t)
	if w := request(h.Portal(), "GET", "/healthz", "", nil); w.Code != http.StatusOK {
		t.Fatalf("healthy: %d %s", w.Code, w.Body)
	}
	f.mu.Lock()
	f.outage = true
	f.mu.Unlock()
	rejected(t, "storage outage", request(h.Portal(), "GET", "/healthz", "", nil), 503, "storage unavailable")
}
