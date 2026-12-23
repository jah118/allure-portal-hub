package hub

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"allure-portal-hub/internal/auth"
	"allure-portal-hub/internal/config"
	"allure-portal-hub/internal/httpjson"
	"allure-portal-hub/internal/model"
	"allure-portal-hub/internal/storage"
	"allure-portal-hub/internal/store"
)

type fakeStorage struct {
	mu              sync.Mutex
	completed       map[string]bool
	files           map[string]string
	repo            map[string]string
	failComplete    bool
	outage          bool
	historyRepo     string
	historyLimit    string
	uploadStatus    int // when set, Storage answers file uploads with this status
	completionCalls map[string]int
	completionAuth  map[string]string
}

func (f *fakeStorage) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.outage {
		w.WriteHeader(503)
		return
	}
	switch {
	case r.URL.Path == "/api/token":
		b, _ := json.Marshal(map[string]string{"url": "http://reports.example", "accessToken": model.ID()})
		httpjson.Write(w, 200, map[string]string{"access_token": "ars1." + base64.RawURLEncoding.EncodeToString(b) + ".signature"})
	case r.URL.Path == "/api/projects/main-branch":
		httpjson.Write(w, 200, map[string]bool{"ok": true})
	case r.URL.Path == "/api/ping":
		httpjson.Write(w, 200, map[string]bool{"pong": true})
	case r.URL.Path == "/api/history":
		f.historyRepo = r.URL.Query().Get("repo")
		f.historyLimit = r.URL.Query().Get("limit")
		httpjson.Write(w, 200, map[string]any{"history": []any{}})
	case r.URL.Path == "/api/reports":
		var v struct {
			ID   string `json:"reportUuid"`
			Repo string `json:"repo"`
		}
		_ = json.NewDecoder(r.Body).Decode(&v)
		f.repo[v.ID] = v.Repo
		httpjson.Write(w, 200, map[string]string{"url": "/" + v.ID})
	case r.Method == "PUT" && strings.HasPrefix(r.URL.Path, "/api/reports/") && !strings.HasSuffix(r.URL.Path, "/files"):
		httpjson.Write(w, 200, map[string]bool{"updated": true})
	case r.URL.Path == "/api/assets" || strings.HasSuffix(r.URL.Path, "/files"):
		if f.uploadStatus != 0 {
			w.WriteHeader(f.uploadStatus)
			return
		}
		b, _ := io.ReadAll(r.Body)
		f.files[r.URL.Path+"?"+r.URL.RawQuery] = string(b)
		httpjson.Write(w, 200, map[string]bool{"uploaded": true})
	case strings.HasSuffix(r.URL.Path, "/complete"):
		id := strings.Split(r.URL.Path, "/")[3]
		if f.completionCalls == nil {
			f.completionCalls = map[string]int{}
			f.completionAuth = map[string]string{}
		}
		f.completionCalls[id]++
		f.completionAuth[id] = r.Header.Get("Authorization")
		if f.failComplete {
			w.WriteHeader(503)
			return
		}
		if f.completed[id] {
			w.WriteHeader(409)
			return
		}
		f.completed[id] = true
		httpjson.Write(w, 200, map[string]bool{"completed": true})
	case strings.HasSuffix(r.URL.Path, "/delete"):
		id := strings.Split(r.URL.Path, "/")[3]
		delete(f.completed, id)
		httpjson.Write(w, 200, map[string]bool{"deleted": true})
	default:
		id, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		if f.completed[id] || f.files["/api/reports/"+id+"/files?path=index.html"] != "" || f.files["/api/reports/"+id+"/files?path=awesome%2Findex.html"] != "" {
			http.Redirect(w, r, "/"+id+"/awesome/index.html", http.StatusFound)
		} else {
			w.WriteHeader(404)
		}
	}
}
func testHub(t *testing.T) (*Hub, *fakeStorage, model.User) {
	t.Helper()
	ctx := context.Background()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "portal.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.DB.Close() })
	f := &fakeStorage{completed: map[string]bool{}, files: map[string]string{}, repo: map[string]string{}}
	up := httptest.NewServer(f)
	t.Cleanup(up.Close)
	c := config.Defaults()
	c.BaseURL, c.ReportBaseURL = "http://portal.example", "http://reports.example"
	c.StorageURL, c.StorageBootstrapToken = up.URL, strings.Repeat("b", 32)
	c.DataDir, c.MaxUploadBytes = t.TempDir(), 2<<20
	h, err := New(ctx, c, s, storage.New(up.URL, c.StorageBootstrapToken, c.ReportBaseURL))
	if err != nil {
		t.Fatal(err)
	}
	hash, err := auth.Password("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	u := model.User{ID: model.ID(), Username: "owner", PasswordHash: hash, Role: "developer", Enabled: true}
	if err = s.SaveUser(ctx, u, true); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"one", "two"} {
		p := model.NewProject()
		p.Slug = slug
		p.Name = slug
		p.OwnerID = u.ID
		if err = s.SaveProject(ctx, p, true); err != nil {
			t.Fatal(err)
		}
	}
	return h, f, u
}
func request(handler http.Handler, method, path, token string, body []byte) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, bytes.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}
func credential(t *testing.T, h *Hub, slug string) string {
	t.Helper()
	token, err := h.Storage.MintToken(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.Store.AddToken(context.Background(), slug, "CI", auth.Hash(token)); err != nil {
		t.Fatal(err)
	}
	return token
}
func create(t *testing.T, h *Hub, token, id string) {
	t.Helper()
	w := request(h.Reports(), "POST", "/api/reports", token, []byte(`{"reportUuid":"`+id+`","repo":"attempted-other-project","branch":"feature/one","reportName":"Build 42"}`))
	if w.Code != 200 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
}

func TestPublishingIsolationAndRevocation(t *testing.T) {
	h, f, _ := testHub(t)
	one := credential(t, h, "one")
	two := credential(t, h, "two")
	create(t, h, one, "uuid-one")
	if f.repo["uuid-one"] != "one" {
		t.Fatal("repo was not canonicalized")
	}
	for _, req := range []struct{ method, path, body string }{{"PUT", "/api/reports/uuid-one/files?path=index.html", "steal"}, {"POST", "/api/reports/uuid-one/complete", `{"historyPoint":{}}`}, {"POST", "/api/report/uuid-one/delete", `{}`}} {
		w := request(h.Reports(), req.method, req.path, two, []byte(req.body))
		if w.Code != 404 {
			t.Fatalf("cross-project %s: %d", req.path, w.Code)
		}
	}
	w := request(h.Reports(), "POST", "/api/reports", two, []byte(`{"reportUuid":"uuid-one","branch":"feature/one"}`))
	if w.Code != 409 {
		t.Fatalf("UUID takeover: %d", w.Code)
	}
	if w = request(h.Reports(), "GET", "/api/history?repo=two&branch=main", one, nil); w.Code != 200 || f.historyRepo != "one" {
		t.Fatal("history scope")
	}
	ts, _ := h.Store.Tokens(context.Background(), "one")
	if err := h.Store.RevokeToken(context.Background(), "one", ts[0].ID); err != nil {
		t.Fatal(err)
	}
	if w = request(h.Reports(), "GET", "/api/history", one, nil); w.Code != 401 {
		t.Fatal("revoked token accepted")
	}
	for _, p := range []string{"/api/token", "/api/projects/main-branch", "/api/anything"} {
		if w = request(h.Reports(), "POST", p, two, []byte(`{}`)); w.Code != 404 {
			t.Fatalf("exposed privileged upstream endpoint %s", p)
		}
	}
}
func TestAssetsAndUploadPaths(t *testing.T) {
	h, _, _ := testHub(t)
	one := credential(t, h, "one")
	two := credential(t, h, "two")
	create(t, h, one, "uuid-one")
	for _, tc := range []struct {
		token, body string
		want        int
	}{{one, "original", 200}, {two, "original", 200}, {two, "replaced", 409}} {
		w := request(h.Reports(), "PUT", "/api/assets?path=app.js", tc.token, []byte(tc.body))
		if w.Code != tc.want {
			t.Fatalf("asset: %d expected %d", w.Code, tc.want)
		}
	}
	for _, p := range []string{"../asset", "/absolute", "x/../y", "x\\y", "x//y", "C:/x", "x/./y", "x%00y"} {
		p = strings.ReplaceAll(p, "\\", "%5C")
		w := request(h.Reports(), "PUT", "/api/reports/uuid-one/files?path="+p, one, []byte("file"))
		if w.Code != 400 {
			t.Fatalf("unsafe path %q: %d", p, w.Code)
		}
	}
	w := request(h.Reports(), "PUT", "/api/reports/uuid-one/files?path=index.html&path=other", one, []byte("file"))
	if w.Code != 400 {
		t.Fatal("duplicate upload path")
	}
}
func TestCompletionRecoveryAndRetention(t *testing.T) {
	h, f, _ := testHub(t)
	token := credential(t, h, "one")
	create(t, h, token, "uuid-one")
	summary := `{"stats":{"total":2,"passed":1,"failed":1},"commitSha":"abcdef","ciRunHref":"https://git.example/build/42"}`
	if w := request(h.Reports(), "PUT", "/api/reports/uuid-one/files?path=awesome/summary.json", token, []byte(summary)); w.Code != 200 {
		t.Fatal(w.Body)
	}
	f.failComplete = true
	if w := request(h.Reports(), "POST", "/api/reports/uuid-one/complete", token, []byte(`{"historyPoint":{}}`)); w.Code != 502 {
		t.Fatal("expected transient completion failure")
	}
	f.completed["uuid-one"] = true
	f.failComplete = false
	if err := h.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	run, _ := h.Store.Run(context.Background(), "uuid-one")
	if run.State != "ready" || run.Summary.Failed != 1 {
		t.Fatalf("recovery %+v", run)
	}
	if w := request(h.Reports(), "PUT", "/api/reports/uuid-one/files?path=index.html", token, []byte("replace")); w.Code != 409 {
		t.Fatal("completed report mutable")
	}
	if w := request(h.Reports(), "POST", "/api/report/uuid-one/delete", token, []byte(`{}`)); w.Code != 403 {
		t.Fatal("CI deleted completed report")
	}
	f.outage = true
	if err := h.Reconcile(context.Background()); err == nil {
		t.Fatal("outage ignored")
	}
	run, _ = h.Store.Run(context.Background(), "uuid-one")
	if run.State != "ready" {
		t.Fatal("outage expired a report")
	}
	f.outage = false
	delete(f.completed, "uuid-one")
	if err := h.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	run, _ = h.Store.Run(context.Background(), "uuid-one")
	if run.State != "expired" {
		t.Fatal("native retention not reflected")
	}
}
func TestPortalAuthorizationAndTemplates(t *testing.T) {
	h, _, u := testHub(t)
	ctx := context.Background()
	if err := h.Store.AddSession(ctx, auth.Hash("session"), u.ID, "csrf", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	portal := h.Portal()
	do := func(method, path, body, csrf string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: "allure-portal-hub_session", Value: "session"})
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", csrf)
		w := httptest.NewRecorder()
		portal.ServeHTTP(w, r)
		return w
	}
	if w := request(portal, "GET", "/login", "", nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `name="password"`) {
		t.Error("anonymous visitors should see the sign-in form")
	}
	for _, p := range []string{"/", "/p/one", "/admin", "/admin/projects/new", "/admin/projects/one"} {
		w := do("GET", p, "", "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), "Allure") {
			t.Fatalf("render %s: %d %s", p, w.Code, w.Body)
		}
	}
	if w := do("POST", "/api/v1/admin/projects", `{"slug":"new","name":"New","defaultBranch":"main","enabled":true}`, ""); w.Code != 403 {
		t.Fatal("missing CSRF accepted")
	}
	if w := do("POST", "/api/v1/admin/projects", `{"slug":"new","name":"New","defaultBranch":"main","enabled":true}`, "csrf"); w.Code != 201 {
		t.Fatalf("create project %d %s", w.Code, w.Body)
	}
	p, _ := h.Store.Project(ctx, "new")
	if p.OwnerID != u.ID {
		t.Fatal("wrong owner")
	}
	other := model.User{ID: model.ID(), Username: "other", Role: "developer", Enabled: true, PasswordHash: u.PasswordHash}
	if err := h.Store.SaveUser(ctx, other, true); err != nil {
		t.Fatal(err)
	}
	p.OwnerID = other.ID
	if err := h.Store.SaveProject(ctx, p, false); err != nil {
		t.Fatal(err)
	}
	if w := do("PUT", "/api/v1/admin/projects/new", `{"name":"Stolen"}`, "csrf"); w.Code != 403 {
		t.Fatal("other owner's settings changed")
	}
	if w := do("POST", "/api/v1/admin/users", `{"username":"evil","role":"admin"}`, "csrf"); w.Code != 403 {
		t.Fatal("developer created admin")
	}
	u.Enabled = false
	if err := h.Store.SaveUser(ctx, u, false); err != nil {
		t.Fatal(err)
	}
	if w := do("GET", "/api/v1/session", "", ""); w.Code != 401 {
		t.Fatal("disabled session survived")
	}
}
func TestProjectDeletionRecoveryAndDraftCleanup(t *testing.T) {
	h, _, _ := testHub(t)
	ctx := context.Background()
	token := credential(t, h, "one")
	create(t, h, token, "uuid-one")
	if err := h.Store.MarkProjectDeleting(ctx, "one"); err != nil {
		t.Fatal(err)
	}
	if err := h.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Store.Project(ctx, "one"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("project remains: %v", err)
	}
	two := credential(t, h, "two")
	if w := request(h.Reports(), "POST", "/api/reports", two, []byte(`{"reportUuid":"uuid-one","branch":"feature/one"}`)); w.Code != 409 {
		t.Fatal("deleted project's UUID was reused")
	}
	create(t, h, two, "uuid-two")
	_, err := h.Store.DB.ExecContext(ctx, `UPDATE reports SET updated_at=? WHERE id='uuid-two'`, time.Now().Add(-25*time.Hour).Unix())
	if err != nil {
		t.Fatal(err)
	}
	if err = h.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	run, _ := h.Store.Run(ctx, "uuid-two")
	if run.State != "deleted" {
		t.Fatal("abandoned draft not removed")
	}
}

func TestLatestUsesAcceptanceOrderAndUploadLimits(t *testing.T) {
	h, _, _ := testHub(t)
	token := credential(t, h, "one")
	create(t, h, token, "older")
	create(t, h, token, "newer")
	for _, id := range []string{"newer", "older"} {
		w := request(h.Reports(), "POST", "/api/reports/"+id+"/complete", token, []byte(`{"historyPoint":{}}`))
		if w.Code != 200 {
			t.Fatal(w.Body)
		}
	}
	r, err := h.Store.Latest(context.Background(), "one", "feature/one")
	if err != nil || r.ID != "newer" {
		t.Fatalf("latest changed by completion order: %+v %v", r, err)
	}
	create(t, h, token, "limit")
	h.Config.MaxUploadBytes = 3
	w := request(h.Reports(), "PUT", "/api/reports/limit/files?path=index.html", token, []byte("four"))
	if w.Code != 413 {
		t.Fatal("upload limit ignored")
	}
	rq := httptest.NewRequest("PUT", "/api/reports/limit/files?path=index.html", strings.NewReader("a"))
	rq.ContentLength = -1
	rq.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	h.Reports().ServeHTTP(w, rq)
	if w.Code != 411 {
		t.Fatal("unknown upload length accepted")
	}
}
func TestPasswordsAndLastAdministrator(t *testing.T) {
	h, _, u := testHub(t)
	if !auth.CheckPassword(u.PasswordHash, "correct horse battery") || auth.CheckPassword(u.PasswordHash, "wrong") {
		t.Fatal("password verification")
	}
	ctx := context.Background()
	u.Role = "admin"
	if err := h.Store.SaveUser(ctx, u, false); err != nil {
		t.Fatal(err)
	}
	disabled, demoted := u, u
	disabled.Enabled, demoted.Role = false, model.RoleDeveloper
	for name, change := range map[string]model.User{"disable": disabled, "demote": demoted} {
		if err := h.Store.SaveUser(ctx, change, false); !errors.Is(err, store.ErrConflict) {
			t.Fatalf("%s the last administrator: %v", name, err)
		}
	}
	if saved, _ := h.Store.User(ctx, u.ID); saved.Role != model.RoleAdmin || !saved.Enabled {
		t.Fatalf("a refused change altered the last administrator: %+v", saved)
	}
	addAdmin(t, h)
	if err := h.Store.SaveUser(ctx, demoted, false); err != nil {
		t.Fatalf("demote with another administrator: %v", err)
	}
}
