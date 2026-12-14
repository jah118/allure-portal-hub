package hub

import (
	"context"
	"testing"

	"allure-portal-hub/internal/auth"
	"allure-portal-hub/internal/model"
	"allure-portal-hub/internal/store"
)

// sharedCredential issues the administrators' shared token with AUTO_CREATE_PROJECTS on.
func sharedCredential(t *testing.T, h *Hub) string {
	t.Helper()
	addAdmin(t, h)
	h.Config.AutoCreateProjects = true
	secret, err := h.Storage.MintToken(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err = h.Store.SetSetting(context.Background(), store.SharedTokenKey, auth.Hash(secret)); err != nil {
		t.Fatal(err)
	}
	return secret
}

// TestPublisherRequestErrors pins the CI API's answers to malformed or out-of-order requests.
func TestPublisherRequestErrors(t *testing.T) {
	h, f, _ := testHub(t)
	ctx := context.Background()
	token := credential(t, h, "one")
	shared := sharedCredential(t, h)
	create(t, h, token, "draft")
	create(t, h, token, "gone")
	if err := h.Store.State(ctx, "gone", model.StateDeleted); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, method, path, token, body string
		status                          int
	}{
		{"history without repo for shared token", "GET", "/api/history", shared, "", 400},
		{"history with invalid branch", "GET", "/api/history?branch=%20bad", token, "", 400},
		{"report with invalid id", "PUT", "/api/reports/not!valid", token, `{}`, 404},
		{"create with malformed body", "POST", "/api/reports", token, `{`, 400},
		{"update with malformed body", "PUT", "/api/reports/draft", token, `{`, 400},
		{"metadata with malformed body", "POST", "/api/reports/draft/metadata", token, `{`, 400},
		{"metadata with invalid URL", "POST", "/api/reports/draft/metadata", token, `{"buildUrl":"javascript:alert(1)"}`, 400},
		{"metadata on deleted report", "POST", "/api/reports/gone/metadata", token, `{}`, 409},
		{"complete deleted report", "POST", "/api/reports/gone/complete", token, `{"historyPoint":{}}`, 409},
		{"complete with malformed body", "POST", "/api/reports/draft/complete", token, `{`, 400},
		{"complete without history point", "POST", "/api/reports/draft/complete", token, `{}`, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if w := request(h.Reports(), tc.method, tc.path, tc.token, []byte(tc.body)); w.Code != tc.status {
				t.Fatalf("got %d %s, want %d", w.Code, w.Body, tc.status)
			}
		})
	}

	// Without a reportUuid the gateway picks one.
	if w := request(h.Reports(), "POST", "/api/reports", token, []byte(`{"branch":"main"}`)); w.Code != 200 {
		t.Fatalf("create without id: %d %s", w.Code, w.Body)
	}

	setOutage(f, true)
	for _, tc := range []struct{ name, method, path, token, body string }{
		{"update during outage", "PUT", "/api/reports/draft", token, `{"branch":"feature/one","name":"renamed"}`},
		{"delete draft during outage", "POST", "/api/report/draft/delete", token, `{}`},
		{"shared token creating a project during outage", "POST", "/api/reports", shared, `{"repo":"brand-new","branch":"main"}`},
	} {
		if w := request(h.Reports(), tc.method, tc.path, tc.token, []byte(tc.body)); w.Code < 500 {
			t.Fatalf("%s: got %d %s, want a server error", tc.name, w.Code, w.Body)
		}
	}
	setOutage(f, false)
	if _, err := h.Store.Project(ctx, "brand-new"); err == nil {
		t.Fatal("project was created although Storage could not set its main branch")
	}
}
