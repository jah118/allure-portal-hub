package hub

import (
	"context"
	"strings"
	"testing"
	"time"

	"allure-portal-hub/internal/auth"
	"allure-portal-hub/internal/model"
)

// TestTokenForms covers issuing, rotating and revoking a CI token from the project settings page.
func TestTokenForms(t *testing.T) {
	h, _, u := testHub(t)
	ctx := context.Background()
	if err := h.Store.AddSession(ctx, auth.Hash("owner"), u.ID, "csrf", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	portal := h.Portal()

	w := form(portal, "/admin/projects/one/tokens", "owner", "csrf=csrf&name=Nightly")
	issued := tokenInPage.FindString(w.Body.String())
	if w.Code != 200 || issued == "" {
		t.Fatalf("issue: %d %s", w.Code, w.Body)
	}
	// Projects can share a name, so the page shows the slug as well.
	if !strings.Contains(w.Body.String(), "publishing access to one (one)") {
		t.Error("the token page must show the project's name and slug")
	}
	tokens, err := h.Store.Tokens(ctx, "one")
	if err != nil || len(tokens) != 1 || tokens[0].Name != "Nightly" {
		t.Fatalf("issued token not stored: %v %+v", err, tokens)
	}
	id := tokens[0].ID

	w = form(portal, "/admin/projects/one/tokens/"+id+"/rotate", "owner", "csrf=csrf")
	rotated := tokenInPage.FindString(w.Body.String())
	if w.Code != 200 || rotated == "" || rotated == issued {
		t.Fatalf("rotate: %d, new secret shown: %t", w.Code, rotated != "" && rotated != issued)
	}
	if _, err = h.Store.TokenProject(ctx, auth.Hash(issued)); err == nil {
		t.Fatal("rotated secret still works")
	}
	if p, err := h.Store.TokenProject(ctx, auth.Hash(rotated)); err != nil || p.Slug != "one" {
		t.Fatalf("new secret does not publish to the project: %v %+v", err, p)
	}
	if w = form(portal, "/admin/projects/one/tokens/missing/rotate", "owner", "csrf=csrf"); w.Code != 404 || !strings.Contains(w.Body.String(), "token not found") {
		t.Fatalf("rotate unknown token: %d", w.Code)
	}

	if w = form(portal, "/admin/projects/one/tokens/"+id+"/revoke", "owner", "csrf=csrf"); w.Code != 303 || w.Header().Get("Location") != "/admin/projects/one" {
		t.Fatalf("revoke: %d %s", w.Code, w.Header().Get("Location"))
	}
	if _, err = h.Store.TokenProject(ctx, auth.Hash(rotated)); err == nil {
		t.Fatal("revoked secret still works")
	}
	if w = form(portal, "/admin/projects/one/tokens/"+id+"/revoke", "owner", "csrf=csrf"); w.Code != 404 {
		t.Fatalf("revoke twice: %d", w.Code)
	}
}

// TestDeleteForms covers deleting one report, a branch's reports and a whole project from the browser.
func TestDeleteForms(t *testing.T) {
	h, _, u := testHub(t)
	ctx := context.Background()
	if err := h.Store.AddSession(ctx, auth.Hash("owner"), u.ID, "csrf", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	portal := h.Portal()
	token := credential(t, h, "one")
	for _, id := range []string{"report-a", "report-b"} {
		create(t, h, token, id)
	}

	w := form(portal, "/admin/projects/one/reports/report-a/delete", "owner", "csrf=csrf&branch=feature/one&before=7")
	if w.Code != 303 || w.Header().Get("Location") != "/p/one?before=7&branch=feature%2Fone" {
		t.Fatalf("delete report: %d %s", w.Code, w.Header().Get("Location"))
	}
	if run := mustRun(t, h, "report-a"); run.State != model.StateDeleted {
		t.Fatalf("report survived deletion: %s", run.State)
	}
	if w = form(portal, "/admin/projects/two/reports/report-b/delete", "owner", "csrf=csrf"); w.Code != 404 || !strings.Contains(w.Body.String(), "report not found") {
		t.Fatalf("delete another project's report: %d", w.Code)
	}

	if w = form(portal, "/admin/projects/one/branches/delete", "owner", "csrf=csrf&branch="); w.Code != 400 || !strings.Contains(w.Body.String(), "branch required") {
		t.Fatalf("delete without branch: %d", w.Code)
	}
	if w = form(portal, "/admin/projects/one/branches/delete", "owner", "csrf=csrf&branch=feature/one"); w.Code != 303 || w.Header().Get("Location") != "/p/one" {
		t.Fatalf("delete branch: %d %s", w.Code, w.Header().Get("Location"))
	}
	if run := mustRun(t, h, "report-b"); run.State != model.StateDeleted {
		t.Fatalf("branch report survived deletion: %s", run.State)
	}

	if w = form(portal, "/admin/projects/missing/delete", "owner", "csrf=csrf"); w.Code != 404 {
		t.Fatalf("delete unknown project: %d", w.Code)
	}
	if w = form(portal, "/admin/projects/two/delete", "owner", "csrf=csrf"); w.Code != 303 || w.Header().Get("Location") != "/admin" {
		t.Fatalf("delete project: %d %s", w.Code, w.Header().Get("Location"))
	}
	if p, err := h.Store.Project(ctx, "two"); err != nil || !p.Deleting {
		t.Fatalf("project not marked for deletion: %v %+v", err, p)
	}
}

func TestUpdateProjectForm(t *testing.T) {
	h, _, u := testHub(t)
	ctx := context.Background()
	if err := h.Store.AddSession(ctx, auth.Hash("owner"), u.ID, "csrf", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	portal := h.Portal()
	w := form(portal, "/admin/projects/one", "owner", "csrf=csrf&name=Renamed&defaultBranch=develop&enabled=on")
	if w.Code != 303 || w.Header().Get("Location") != "/admin/projects/one" {
		t.Fatalf("update: %d %s", w.Code, w.Body)
	}
	if p, err := h.Store.Project(ctx, "one"); err != nil || p.Name != "Renamed" || p.DefaultBranch != "develop" {
		t.Fatalf("update not saved: %v %+v", err, p)
	}
	if w = form(portal, "/admin/projects/missing", "owner", "csrf=csrf&name=Renamed"); w.Code != 404 {
		t.Fatalf("update unknown project: %d", w.Code)
	}
}

func TestSharedTokenFormStorageOutage(t *testing.T) {
	h, f, _ := testHub(t)
	admin := addAdmin(t, h)
	if err := h.Store.AddSession(context.Background(), auth.Hash("admin"), admin.ID, "csrf", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	h.Config.AutoCreateProjects = true
	setOutage(f, true)
	if w := form(h.Portal(), "/admin/shared-token", "admin", "csrf=csrf"); w.Code != 502 || tokenInPage.MatchString(w.Body.String()) {
		t.Fatalf("shared token during outage: %d", w.Code)
	}
}
