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
)

func TestAdminAPI(t *testing.T) {
	h, _, u := testHub(t)
	ctx := context.Background()
	if err := h.Store.AddSession(ctx, auth.Hash("api"), u.ID, "csrf", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	portal := h.Portal()
	do := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: "allure-portal-hub_session", Value: "api"})
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", "csrf")
		w := httptest.NewRecorder()
		portal.ServeHTTP(w, r)
		return w
	}

	if w := do("POST", "/api/v1/admin/projects/one/tokens", `{"name":"CI"}`); w.Code != http.StatusCreated {
		t.Fatalf("create token: %d %s", w.Code, w.Body)
	}

	token := credential(t, h, "one")
	create(t, h, token, "slash-branch")
	if w := do("DELETE", "/api/v1/admin/projects/one/branches/feature/one", ""); w.Code != http.StatusOK {
		t.Fatalf("delete branch with slash: %d %s", w.Code, w.Body)
	}
	if run := mustRun(t, h, "slash-branch"); run.State != model.StateDeleted {
		t.Fatalf("branch report not deleted: %s", run.State)
	}

	if w := do("GET", "/api/v1/admin/users", ""); w.Code != http.StatusForbidden {
		t.Fatalf("developer listed users: %d", w.Code)
	}
	if w := do("GET", "/api/v1/unknown", ""); w.Code != http.StatusNotFound || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("unknown API route: %d %s", w.Code, w.Header().Get("Content-Type"))
	}

	if w := do("DELETE", "/api/v1/admin/projects/two", ""); w.Code != http.StatusAccepted || !strings.Contains(w.Body.String(), `"deleting"`) {
		t.Fatalf("delete project: %d %s", w.Code, w.Body)
	}
	if w := do("POST", "/api/v1/admin/projects/two/tokens", `{"name":"late"}`); w.Code != http.StatusConflict {
		t.Fatalf("token for deleting project: %d", w.Code)
	}
}
