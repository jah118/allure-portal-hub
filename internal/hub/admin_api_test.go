package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"allure-portal-hub/internal/auth"
	"allure-portal-hub/internal/model"
	"allure-portal-hub/internal/store"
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

	if w := do("GET", "/api/v1/projects/one/reports?branch=none", ""); strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("empty report list must be a JSON array: %s", w.Body)
	}
	// The response is the stored project: server fields are filled in and read-only input is ignored.
	w := do("POST", "/api/v1/admin/projects", `{"slug":"three","name":"Three","repositoryUrl":"","runCount":99}`)
	if body := w.Body.String(); w.Code != http.StatusCreated || !strings.Contains(body, `"ownerName":"owner"`) ||
		strings.Contains(body, `"createdAt":0`) || !strings.Contains(body, `"runCount":0`) {
		t.Fatalf("create project: %d %s", w.Code, body)
	}

	if w := do("DELETE", "/api/v1/admin/projects/two", ""); w.Code != http.StatusAccepted || !strings.Contains(w.Body.String(), `"deleting"`) {
		t.Fatalf("delete project: %d %s", w.Code, w.Body)
	}
	if w := do("POST", "/api/v1/admin/projects/two/tokens", `{"name":"late"}`); w.Code != http.StatusConflict {
		t.Fatalf("token for deleting project: %d", w.Code)
	}

	u.Role = model.RoleAdmin
	if err := h.Store.SaveUser(ctx, u, false); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.AddSession(ctx, auth.Hash("api"), u.ID, "csrf", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if w := do("PUT", "/api/v1/admin/users/missing", `{"username":"ghost","role":"developer","enabled":true}`); w.Code != http.StatusNotFound {
		t.Fatalf("update unknown user: %d %s", w.Code, w.Body)
	}
	// Updates merge: fields left out keep their values, so a partial body cannot disable an account.
	w = do("POST", "/api/v1/admin/users", `{"username":"second","password":"another secure password","role":"developer","enabled":true}`)
	var second model.User
	if err := json.Unmarshal(w.Body.Bytes(), &second); err != nil || w.Code != http.StatusCreated {
		t.Fatalf("create user: %d %s", w.Code, w.Body)
	}
	w = do("PUT", "/api/v1/admin/users/"+second.ID, `{"role":"admin"}`)
	if saved, err := h.Store.User(ctx, second.ID); err != nil || w.Code != http.StatusOK ||
		saved.Username != "second" || saved.Role != model.RoleAdmin || !saved.Enabled {
		t.Fatalf("partial user update: %d %s %+v", w.Code, w.Body, saved)
	}
	if w := do("PUT", "/api/v1/admin/users/"+second.ID, `{"username":"owner"}`); w.Code != http.StatusConflict {
		t.Fatalf("duplicate username: %d %s", w.Code, w.Body)
	}
}

func TestReportListLinksToNextPage(t *testing.T) {
	h, _, _ := testHub(t)
	ctx := context.Background()
	var last model.Run
	for i := range store.RunsPageSize + 1 {
		run, err := h.Store.Reserve(ctx, model.Run{ID: fmt.Sprintf("run-%d", i), ProjectSlug: "one", Branch: "a b"})
		if err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			last = run // the oldest report on the first, newest-first page
		}
	}
	w := request(h.Portal(), "GET", "/api/v1/projects/one/reports?branch=a+b", "", nil)
	want := fmt.Sprintf(`</api/v1/projects/one/reports?before=%d&branch=a+b>; rel="next"`, last.Sequence)
	if got := w.Header().Get("Link"); got != want {
		t.Fatalf("first page link: %q, want %q", got, want)
	}
	w = request(h.Portal(), "GET", fmt.Sprintf("/api/v1/projects/one/reports?branch=a+b&before=%d", last.Sequence), "", nil)
	if got := w.Header().Get("Link"); got != "" || !strings.Contains(w.Body.String(), `"run-0"`) {
		t.Fatalf("last page: link %q body %s", got, w.Body)
	}
}

func TestSummaryKeepsPublisherMetadata(t *testing.T) {
	h, _, _ := testHub(t)
	token := credential(t, h, "one")
	create(t, h, token, "meta")
	if w := request(h.Reports(), "POST", "/api/reports/meta/metadata", token, []byte(`{"commitSha":"sent"}`)); w.Code != http.StatusOK {
		t.Fatalf("metadata: %d %s", w.Code, w.Body)
	}
	summary := `{"stats":{"total":3,"passed":3},"ci":{"commitSha":"from-summary","targetBranch":"main"}}`
	if w := request(h.Reports(), "PUT", "/api/reports/meta/files?path=summary.json", token, []byte(summary)); w.Code != http.StatusOK {
		t.Fatalf("summary: %d %s", w.Code, w.Body)
	}
	run := mustRun(t, h, "meta")
	if run.Summary.Total != 3 || run.Metadata.CommitSHA != "sent" || run.Metadata.TargetBranch != "main" {
		t.Fatalf("summary replaced publisher metadata: %+v %+v", run.Summary, run.Metadata)
	}
}

// TestUpdateProjectAPI covers the JSON settings update: present fields change, absent ones are kept.
func TestUpdateProjectAPI(t *testing.T) {
	h, _, u := testHub(t)
	do := sessionClient(t, h, u)
	w := do("PUT", "/api/v1/admin/projects/one", "csrf", `{"name":"Renamed"}`)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"name":"Renamed"`) || !strings.Contains(w.Body.String(), `"defaultBranch":"main"`) {
		t.Fatalf("update: %d %s", w.Code, w.Body)
	}
	rejected(t, "malformed body", do("PUT", "/api/v1/admin/projects/one", "csrf", `{`), http.StatusBadRequest, "")
	rejected(t, "invalid branch", do("PUT", "/api/v1/admin/projects/one", "csrf", `{"defaultBranch":" main"}`), http.StatusBadRequest, "main branch")
	rejected(t, "unknown project", do("PUT", "/api/v1/admin/projects/missing", "csrf", `{"name":"x"}`), http.StatusNotFound, "")
	rejected(t, "malformed create", do("POST", "/api/v1/admin/projects", "csrf", `{`), http.StatusBadRequest, "")
	rejected(t, "duplicate create", do("POST", "/api/v1/admin/projects", "csrf", `{"slug":"one","name":"One"}`), http.StatusConflict, "already in use")
	rejected(t, "delete unknown project", do("DELETE", "/api/v1/admin/projects/missing", "csrf"), http.StatusNotFound, "")
}

func TestListProjectsHidesDeletingProjects(t *testing.T) {
	h, _, _ := testHub(t)
	ctx := context.Background()
	projects, err := h.Store.Projects(ctx)
	if err != nil || len(projects) == 0 {
		t.Fatal("fixture has no projects", err)
	}
	for _, p := range projects {
		if err = h.Store.MarkProjectDeleting(ctx, p.Slug); err != nil {
			t.Fatal(err)
		}
	}
	// An empty list must stay a JSON array for API clients.
	if w := request(h.Portal(), "GET", "/api/v1/projects", "", nil); w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("list projects: %d %s", w.Code, w.Body)
	}
}
