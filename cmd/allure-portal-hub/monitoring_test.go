package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"allure-portal-hub/internal/store"
)

func TestMonitoring(t *testing.T) {
	s, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "portal.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	servers := map[string]*http.Server{
		"portal":  {Handler: http.NotFoundHandler()},
		"reports": {Handler: http.RedirectHandler("/", http.StatusFound)},
	}
	ops := monitoring(s.DB, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }, servers)
	get := func(h http.Handler, path string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != status {
			t.Fatalf("%s: got %d, want %d", path, w.Code, status)
		}
		return w.Body.String()
	}
	get(servers["portal"].Handler, "/private-project", 404)
	get(servers["reports"].Handler, "/private-project", 302)
	get(ops, "/readyz", 503)
	get(ops, "/livez", 200)
	metrics := get(ops, "/metrics", 200)
	for _, sample := range []string{
		`allure_hub_http_requests_total{code="404",method="get",server="portal"} 1`,
		`allure_hub_http_requests_total{code="302",method="get",server="reports"} 1`,
		`allure_hub_http_request_duration_seconds_count{server="reports"} 1`,
		`allure_hub_http_requests_in_flight{server="portal"} 0`,
		"go_goroutines ", "go_sql_open_connections",
	} {
		if !strings.Contains(metrics, sample) {
			t.Errorf("missing %s", sample)
		}
	}
	if strings.Contains(metrics, "private-project") {
		t.Error("metrics contain request path")
	}
}
