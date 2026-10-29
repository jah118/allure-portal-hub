package hub

import (
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"allure-portal-hub/internal/auth"
	"allure-portal-hub/internal/model"
)

func TestPublicationDiagnosticsRecoverWithoutLosingLatest(t *testing.T) {
	h, f, _ := testHub(t)
	ctx := context.Background()
	token := credential(t, h, "one")
	create(t, h, token, "previous-ready")
	if err := h.Store.FinishCompletion(ctx, "previous-ready"); err != nil {
		t.Fatal(err)
	}
	create(t, h, token, "retry-completion")
	f.failComplete = true
	w := request(h.Reports(), "POST", "/api/reports/retry-completion/complete", token, []byte(`{"historyPoint":{}}`))
	if w.Code != 502 {
		t.Fatal(w.Code, w.Body.String())
	}
	r := mustRun(t, h, "retry-completion")
	if r.State != "completing" || !strings.Contains(r.PublicationError, "retries automatically") {
		t.Fatalf("missing diagnostic: %+v", r)
	}
	if latest, err := h.Store.Latest(ctx, "one", "feature/one"); err != nil || latest.ID != "previous-ready" {
		t.Fatal("failed publication displaced latest", latest, err)
	}
	old := time.Now().Add(-2 * time.Hour).Unix()
	if _, err := h.Store.DB.ExecContext(ctx, `UPDATE reports SET updated_at=? WHERE id=?`, old, r.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.Reconcile(ctx); err == nil {
		t.Fatal("expected recovery error")
	}
	if mustRun(t, h, r.ID).UpdatedAt != old {
		t.Fatal("diagnostic retry postponed draft expiry")
	}
	w = request(h.Portal(), "GET", "/p/one", "", nil)
	if !strings.Contains(w.Body.String(), "Confirming publication") || !strings.Contains(w.Body.String(), "retries automatically") || strings.Contains(w.Body.String(), token) {
		t.Fatal("missing or unsafe publication feedback")
	}
	f.failComplete = false
	if err := h.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	r = mustRun(t, h, r.ID)
	if r.State != "ready" || r.PublicationError != "" {
		t.Fatalf("diagnostic survived recovery: %+v", r)
	}
}

func TestBranchPickerAndCISetup(t *testing.T) {
	h, _, u := testHub(t)
	ctx := context.Background()
	branch := "feature/plus+and&equals=1"
	if _, err := h.Store.Reserve(ctx, model.Run{ID: "branch-test", ProjectSlug: "one", Branch: branch}); err != nil {
		t.Fatal(err)
	}
	w := request(h.Portal(), "GET", "/p/one?branch=feature%2Fplus%2Band%26equals%3D1", "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `<select id="branch" name="branch">`) || !strings.Contains(html.UnescapeString(w.Body.String()), `value="`+branch+`" selected`) {
		t.Fatal("branch picker lost branch identity", w.Body.String())
	}
	if err := h.Store.AddSession(ctx, auth.Hash("setup-session"), u.ID, "setup-csrf", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/admin/projects/one", nil)
	r.AddCookie(&http.Cookie{Name: "allure-portal-hub_session", Value: "setup-session"})
	w = httptest.NewRecorder()
	h.Portal().ServeHTTP(w, r)
	for _, want := range []string{"Connect CI", "YOUR_FORGE", "YOUR_REGISTRY", "${{ secrets.ALLURE_TOKEN }}", "from_secret: allure_token", "trusted pipelines"} {
		if !strings.Contains(html.UnescapeString(w.Body.String()), want) {
			t.Errorf("missing setup text: %s", want)
		}
	}
}
