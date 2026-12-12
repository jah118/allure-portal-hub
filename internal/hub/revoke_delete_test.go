package hub

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"allure-portal-hub/internal/auth"
	"allure-portal-hub/internal/model"
	"allure-portal-hub/internal/store"
)

// sessionClient sends JSON portal requests as u with a session cookie and the given CSRF header.
func sessionClient(t *testing.T, h *Hub, u model.User) func(method, path, csrf string) *httptest.ResponseRecorder {
	t.Helper()
	if err := h.Store.AddSession(context.Background(), auth.Hash("session-"+u.ID), u.ID, "csrf", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	portal := h.Portal()
	return func(method, path, csrf string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.AddCookie(&http.Cookie{Name: "allure-portal-hub_session", Value: "session-" + u.ID})
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", csrf)
		w := httptest.NewRecorder()
		portal.ServeHTTP(w, r)
		return w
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

	outsider := model.User{ID: model.ID(), Username: "outsider", PasswordHash: u.PasswordHash, Role: model.RoleDeveloper, Enabled: true}
	if err := h.Store.SaveUser(ctx, outsider, true); err != nil {
		t.Fatal(err)
	}
	for name, w := range map[string]*httptest.ResponseRecorder{
		"missing CSRF": do("DELETE", path, ""),
		// The owner owns both projects; the token must still only be revocable through its own project.
		"other project": do("DELETE", "/api/v1/admin/projects/two/tokens/"+tokens[0].ID, "csrf"),
		"outsider":      sessionClient(t, h, outsider)("DELETE", path, "csrf"),
	} {
		if w.Code < 400 {
			t.Fatalf("%s revoked the token: %d %s", name, w.Code, w.Body)
		}
	}
	if _, err := h.Store.TokenProject(ctx, auth.Hash(secret)); err != nil {
		t.Fatal("a rejected revocation removed the token:", err)
	}

	if w := do("DELETE", path, "csrf"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"revoked":true`) {
		t.Fatalf("revoke: %d %s", w.Code, w.Body)
	}
	if _, err := h.Store.TokenProject(ctx, auth.Hash(secret)); err != store.ErrNotFound {
		t.Fatal("revoked token still resolves:", err)
	}
	if w := request(h.Reports(), "GET", "/api/history", secret, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token published: %d", w.Code)
	}
	if w := do("DELETE", path, "csrf"); w.Code != http.StatusNotFound {
		t.Fatalf("second revoke: %d %s", w.Code, w.Body)
	}
}

func TestDeleteReportAPI(t *testing.T) {
	h, _, u := testHub(t)
	create(t, h, credential(t, h, "one"), "doomed")
	do := sessionClient(t, h, u)

	for name, w := range map[string]*httptest.ResponseRecorder{
		"missing CSRF":  do("DELETE", "/api/v1/admin/projects/one/reports/doomed", ""),
		"other project": do("DELETE", "/api/v1/admin/projects/two/reports/doomed", "csrf"),
	} {
		if w.Code < 400 {
			t.Fatalf("%s deleted the report: %d %s", name, w.Code, w.Body)
		}
	}
	if run := mustRun(t, h, "doomed"); run.State == model.StateDeleted {
		t.Fatal("a rejected delete removed the report")
	}

	if w := do("DELETE", "/api/v1/admin/projects/one/reports/doomed", "csrf"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"deleted":true`) {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if run := mustRun(t, h, "doomed"); run.State != model.StateDeleted {
		t.Fatalf("report state after delete: %s", run.State)
	}
	if w := do("DELETE", "/api/v1/admin/projects/one/reports/missing", "csrf"); w.Code != http.StatusNotFound {
		t.Fatalf("delete unknown report: %d %s", w.Code, w.Body)
	}
}

func TestLogoutEndsSession(t *testing.T) {
	h, _, u := testHub(t)
	do := sessionClient(t, h, u)
	if w := do("GET", "/api/v1/session", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"owner"`) {
		t.Fatalf("session before logout: %d %s", w.Code, w.Body)
	}
	// The sign-out button posts a form carrying the CSRF token.
	r := httptest.NewRequest("POST", "/logout", strings.NewReader("csrf=csrf"))
	r.AddCookie(&http.Cookie{Name: "allure-portal-hub_session", Value: "session-" + u.ID})
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.Portal().ServeHTTP(w, r)
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Set-Cookie"), "Max-Age=0") {
		t.Fatalf("logout: %d %q", w.Code, w.Header().Get("Set-Cookie"))
	}
	if _, err := h.Store.Session(context.Background(), auth.Hash("session-"+u.ID)); err == nil {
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
	if w := request(h.Portal(), "GET", "/healthz", "", nil); w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "storage") {
		t.Fatalf("storage outage: %d %s", w.Code, w.Body)
	}
}
