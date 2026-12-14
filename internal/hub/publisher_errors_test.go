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

	const badJSON = "invalid or oversized JSON body"
	for _, tc := range []struct {
		name, method, path, token, body string
		status                          int
		reason                          string
	}{
		{"history without repo for shared token", "GET", "/api/history", shared, "", 400, "repo is required"},
		{"history with invalid branch", "GET", "/api/history?branch=%20bad", token, "", 400, "invalid branch"},
		{"report with invalid id", "PUT", "/api/reports/not!valid", token, `{}`, 404, "unsupported publishing endpoint"},
		{"create with malformed body", "POST", "/api/reports", token, `{`, 400, badJSON},
		{"update with malformed body", "PUT", "/api/reports/draft", token, `{`, 400, badJSON},
		{"metadata with malformed body", "POST", "/api/reports/draft/metadata", token, `{`, 400, badJSON},
		{"metadata with invalid URL", "POST", "/api/reports/draft/metadata", token, `{"buildUrl":"javascript:alert(1)"}`, 400, "invalid CI metadata"},
		{"metadata on deleted report", "POST", "/api/reports/gone/metadata", token, `{}`, 409, "report is immutable"},
		{"complete deleted report", "POST", "/api/reports/gone/complete", token, `{"historyPoint":{}}`, 409, "report is immutable"},
		{"complete with malformed body", "POST", "/api/reports/draft/complete", token, `{`, 400, badJSON},
		{"complete without history point", "POST", "/api/reports/draft/complete", token, `{}`, 400, "historyPoint is required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rejected(t, tc.name, request(h.Reports(), tc.method, tc.path, tc.token, []byte(tc.body)), tc.status, tc.reason)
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
		rejected(t, tc.name, request(h.Reports(), tc.method, tc.path, tc.token, []byte(tc.body)), 502, "report storage unavailable")
	}
	setOutage(f, false)
	if _, err := h.Store.Project(ctx, "brand-new"); err == nil {
		t.Fatal("project was created although Storage could not set its main branch")
	}
}
