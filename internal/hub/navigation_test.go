package hub

import (
	"context"
	"html"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"allure-portal-hub/internal/model"
)

func TestReportViewerNavigation(t *testing.T) {
	h, _, _ := testHub(t)
	ctx := context.Background()
	project, err := h.Store.Project(ctx, "one")
	if err != nil {
		t.Fatal(err)
	}
	project.Name = `<script>alert("project")</script>`
	if err := h.Store.SaveProject(ctx, project, false); err != nil {
		t.Fatal(err)
	}
	branch := "feature/plus+and&equals=1"
	for _, state := range []string{"ready", "draft", "expired", "deleted"} {
		id := "viewer-" + state
		if _, err := h.Store.Reserve(ctx, model.Run{ID: id, ProjectSlug: "one", Branch: branch}); err != nil {
			t.Fatal(err)
		}
		if err := h.Store.State(ctx, id, state); err != nil {
			t.Fatal(err)
		}
		w := request(h.Reports(), "GET", "/-/view/"+id, "", nil)
		if state != "ready" {
			if w.Code != 404 {
				t.Fatalf("%s: %d", state, w.Code)
			}
			continue
		}
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
		for _, want := range []string{`src="/viewer-ready"`, "Back to project", "All projects", "Open report directly", html.EscapeString(project.Name), "branch=" + url.QueryEscape(branch)} {
			if !strings.Contains(w.Body.String(), want) {
				t.Errorf("missing %q: %s", want, w.Body)
			}
		}
		if strings.Contains(w.Body.String(), "<script>") {
			t.Fatal("project name was not escaped")
		}
		if w.Header().Get("Set-Cookie") != "" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-src 'self'") || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("unexpected viewer headers", w.Header())
		}
	}
	for _, id := range []string{"missing", "bad.id"} {
		if w := request(h.Reports(), "GET", "/-/view/"+id, "", nil); w.Code != 404 {
			t.Fatal(id, w.Code)
		}
	}
	if w := request(h.Reports(), "GET", "/-/viewer.css", "", nil); w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/css") {
		t.Fatal(w.Code, w.Header())
	}
	if err := h.Store.MarkProjectDeleting(ctx, "one"); err != nil {
		t.Fatal(err)
	}
	if w := request(h.Reports(), "GET", "/-/view/viewer-ready", "", nil); w.Code != 404 {
		t.Fatal("deleting project still visible", w.Code)
	}
}

func TestProjectSwitcherLinks(t *testing.T) {
	h, _, _ := testHub(t)
	ctx := context.Background()
	p, err := h.Store.Project(ctx, "two")
	if err != nil {
		t.Fatal(err)
	}
	p.Enabled = false // Disabled publishing does not hide public project history.
	if err := h.Store.SaveProject(ctx, p, false); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/p/one?branch=feature%2Fone&before=42", nil)
	w := httptest.NewRecorder()
	h.Portal().ServeHTTP(w, r)
	for _, want := range []string{`data-project-switcher`, `href="/p/two"`, `href="/p/one" aria-current="page"`, `data-project-search`, `data-project-empty`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("missing %s: %s", want, w.Body)
		}
	}
	if err := h.Store.MarkProjectDeleting(ctx, "two"); err != nil {
		t.Fatal(err)
	}
	links, err := h.Store.ProjectLinks(ctx)
	if err != nil || len(links) != 1 || links[0].Slug != "one" {
		t.Fatal(links, err)
	}
}

func TestViewerDoesNotShadowReportFiles(t *testing.T) {
	h, upstream, _ := testHub(t)
	for _, id := range []string{"ordinary", "view"} {
		if !model.ValidID(id) {
			t.Fatal("ID unexpectedly invalid", id)
		}
		if _, err := h.Store.Reserve(context.Background(), model.Run{ID: id, ProjectSlug: "one", Branch: "main"}); err != nil {
			t.Fatal(err)
		}
		if err := h.Store.State(context.Background(), id, model.StateReady); err != nil {
			t.Fatal(err)
		}
		upstream.completed[id] = true
		w := request(h.Reports(), "GET", "/"+id+"/index.html", "", nil)
		if w.Code != 302 {
			t.Fatalf("report %q was not forwarded: %d %s", id, w.Code, w.Body)
		}
		if w := request(h.Reports(), "GET", "/-/view/"+id, "", nil); w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
	}
	w := request(h.Reports(), "GET", "/-/viewer.js", "", nil)
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") {
		t.Fatal(w.Code, w.Header())
	}
}
