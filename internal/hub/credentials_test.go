package hub

import (
	"context"
	"encoding/json"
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

func TestRotateProjectToken(t *testing.T) {
	h, f, u := testHub(t)
	ctx := context.Background()
	old := credential(t, h, "one")
	tokens, err := h.Store.Tokens(ctx, "one")
	if err != nil {
		t.Fatal(err)
	}
	credential := tokens[0]
	if _, err := h.Store.TokenProject(ctx, auth.Hash(old)); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.AddSession(ctx, auth.Hash("browser"), u.ID, "csrf", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	portal := h.Portal()
	sessionToken := "browser"
	do := func(method, path, csrf string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(`{}`))
		r.AddCookie(&http.Cookie{Name: "allure-portal-hub_session", Value: sessionToken})
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", csrf)
		w := httptest.NewRecorder()
		portal.ServeHTTP(w, r)
		return w
	}
	path := "/api/v1/admin/projects/one/tokens/" + credential.ID + "/rotate"
	formPath := "/admin/projects/one/tokens/" + credential.ID + "/rotate"
	for _, tc := range []struct {
		path, csrf string
		status     int
	}{
		{path, "", 403},
		{"/api/v1/admin/projects/two/tokens/" + credential.ID + "/rotate", "csrf", 404},
	} {
		if w := do("POST", tc.path, tc.csrf); w.Code != tc.status {
			t.Fatalf("rotation boundary: %d %s", w.Code, w.Body)
		}
	}
	outsider := model.User{ID: model.ID(), Username: "outsider", PasswordHash: u.PasswordHash, Role: "developer", Enabled: true}
	if err := h.Store.SaveUser(ctx, outsider, true); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.AddSession(ctx, auth.Hash("outsider"), outsider.ID, "csrf", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	sessionToken = "outsider"
	if w := do("POST", path, "csrf"); w.Code != 403 {
		t.Fatalf("another user rotated the token: %d %s", w.Code, w.Body)
	}
	sessionToken = "browser"
	f.outage = true
	if w := do("POST", path, "csrf"); w.Code != 502 {
		t.Fatalf("rotation outage: %d %s", w.Code, w.Body)
	}
	f.outage = false
	if _, err := h.Store.TokenProject(ctx, auth.Hash(old)); err != nil {
		t.Fatal("failed rotation revoked the old token", err)
	}
	w := do("POST", path, "csrf")
	var rotated struct {
		Token      string      `json:"token"`
		Credential model.Token `json:"credential"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &rotated) != nil {
		t.Fatalf("rotate: %d %s", w.Code, w.Body)
	}
	if rotated.Token == "" || rotated.Token == old || rotated.Credential.ID != credential.ID || rotated.Credential.Name != credential.Name || rotated.Credential.LastUsedAt != 0 {
		t.Fatalf("rotation changed identity or reused secret: %+v", rotated.Credential)
	}
	if _, err := h.Store.TokenProject(ctx, auth.Hash(old)); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("old token still valid", err)
	}
	if project, err := h.Store.TokenProject(ctx, auth.Hash(rotated.Token)); err != nil || project.Slug != "one" {
		t.Fatal("new token not scoped to original project", err)
	}
	if w := do("GET", "/api/v1/admin/projects/one/tokens", ""); w.Code != 200 || strings.Contains(w.Body.String(), rotated.Token) {
		t.Fatal("listing exposed rotated secret")
	}
	if w := do("GET", "/admin/projects/one", ""); w.Code != 200 || !strings.Contains(w.Body.String(), formPath) || !strings.Contains(w.Body.String(), `data-confirm=`) || !strings.Contains(w.Body.String(), "Rotate token") {
		t.Fatal("rotation or confirmation missing from credentials", w.Code)
	}
}

func TestDeletingProjectStatusUpdates(t *testing.T) {
	h, _, u := testHub(t)
	ctx := context.Background()
	if err := h.Store.AddSession(ctx, auth.Hash("browser"), u.ID, "csrf", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.MarkProjectDeleting(ctx, "one"); err != nil {
		t.Fatal(err)
	}
	portal := h.Portal()
	do := func(path string, authenticated bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if authenticated {
			r.AddCookie(&http.Cookie{Name: "allure-portal-hub_session", Value: "browser"})
		}
		w := httptest.NewRecorder()
		portal.ServeHTTP(w, r)
		return w
	}
	if w := do("/admin", true); w.Code != 200 || !strings.Contains(w.Body.String(), `data-deleting="one"`) || !strings.Contains(w.Body.String(), `src="/page.js"`) {
		t.Error("pending project card does not check completion")
	}
	if w := do("/api/v1/projects/one", true); w.Code != 200 || !strings.Contains(w.Body.String(), `"deleting":true`) {
		t.Error("owner cannot distinguish pending deletion from completion", w.Code)
	}
	if w := do("/api/v1/projects/one", false); w.Code != 404 {
		t.Fatal("pending project exposed publicly", w.Code)
	}
	if err := h.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if w := do("/api/v1/projects/one", true); w.Code != 404 {
		t.Fatal("completed deletion still pending", w.Code)
	}
}
