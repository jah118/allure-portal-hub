package hub

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"allure-portal-hub/internal/model"
)

func TestLatestReportFeedbackAndNavigation(t *testing.T) {
	h, _, _ := testHub(t)
	portal := h.Portal()
	do := func(path, accept string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Accept", accept)
		w := httptest.NewRecorder()
		portal.ServeHTTP(w, r)
		return w
	}
	branch := "feature/plus+and&equals=1"
	query := "?branch=feature%2Fplus%2Band%26equals%3D1"
	path := "/p/one/latest" + query
	apiPath := "/api/v1/projects/one/latest" + query
	w := do(path, "text/html")
	if w.Code != 404 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("direct browser request should show HTML: %d %s", w.Code, w.Body)
	}
	for _, want := range []string{`<dialog id="latest-error"`, ` open`, "no published report for this branch", `action="/p/one"`, `method="dialog"`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("missing error feedback %q", want)
		}
	}
	w = do(apiPath, "application/json")
	if w.Code != 404 || !strings.Contains(w.Body.String(), `"error":"no published report for this branch"`) {
		t.Fatal("missing report should remain an actionable JSON error", w.Code, w.Body)
	}
	if _, err := h.Store.Reserve(t.Context(), model.Run{ID: "draft", ProjectSlug: "one", Branch: "draft"}); err != nil {
		t.Fatal(err)
	}
	for _, run := range []model.Run{{ID: "latest-main", ProjectSlug: "one", Branch: "main"}, {ID: "latest-feature", ProjectSlug: "one", Branch: branch}} {
		if _, err := h.Store.Reserve(context.Background(), run); err != nil {
			t.Fatal(err)
		}
		if err := h.Store.FinishCompletion(context.Background(), run.ID); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ path, api, id string }{{"/p/one/latest", "/api/v1/projects/one/latest", "latest-main"}, {path, apiPath, "latest-feature"}} {
		want := h.Config.ReportBaseURL + "/-/view/" + tc.id
		w = do(tc.path, "text/html")
		if w.Code != 302 || w.Header().Get("Location") != want {
			t.Fatal("available report did not redirect", w.Code, w.Header())
		}
		w = do(tc.api, "application/json")
		var result struct {
			URL string `json:"url"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.URL != want {
			t.Fatalf("latest link could not resolve its report: %d %s", w.Code, w.Body)
		}
	}
	for path, want := range map[string]bool{
		"/p/one?branch=draft":            false,
		"/p/one?branch=missing&before=1": false,
		"/p/one?before=1":                true,
	} {
		if got := strings.Contains(do(path, "text/html").Body.String(), "data-latest"); got != want {
			t.Errorf("%s: latest link = %t, want %t", path, got, want)
		}
	}
	w = do("/p/one", "text/html")
	if !strings.Contains(w.Body.String(), "data-latest") || !strings.Contains(w.Body.String(), `<dialog id="latest-error"`) {
		t.Fatal("project page does not provide inline latest-report feedback")
	}
}

func TestBranchDeleteAvailability(t *testing.T) {
	h, _, u := testHub(t)
	do := sessionClient(t, h, u)
	for _, state := range []string{model.StateDeleted, model.StateExpired, model.StateDeleting, model.StateReady} {
		run := model.Run{ID: state, ProjectSlug: "one", Branch: "feature"}
		if _, err := h.Store.Reserve(t.Context(), run); err != nil {
			t.Fatal(err)
		}
		if err := h.Store.State(t.Context(), run.ID, state); err != nil {
			t.Fatal(err)
		}
		// The active run can be outside the current history page.
		w := do("GET", "/p/one?branch=feature&before=2", "")
		if w.Code != 200 || strings.Contains(w.Body.String(), "/branches/delete") != (state == model.StateReady) {
			t.Errorf("unexpected branch delete availability after adding %s", state)
		}
	}
}
