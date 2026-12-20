package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"allure-portal-hub/internal/store"
)

func TestMonitoring(t *testing.T) {
	s, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "portal.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.DB.Close() }()
	servers := map[string]*http.Server{
		"portal":  {Handler: http.NotFoundHandler()},
		"reports": {Handler: http.RedirectHandler("/", http.StatusFound)},
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	m := newMonitor(s.DB)
	checks := 0
	ops := m.handler(ctx, func(context.Context) error {
		checks++
		if checks == 2 {
			stop()
		}
		return nil
	}, servers)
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
	get(ops, "/readyz", 200)
	get(ops, "/readyz", 503) // Shutdown starts during the check.
	get(ops, "/readyz", 503) // Already draining, skip dependencies.
	if checks != 2 {
		t.Fatalf("unexpected dependency checks: %d", checks)
	}
	get(ops, "/livez", 200)
	var failure error
	transport := m.storageTransport(promhttp.RoundTripperFunc(func(*http.Request) (*http.Response, error) {
		if failure != nil {
			return nil, failure
		}
		return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
	}))
	for _, failure = range []error{nil, context.DeadlineExceeded, context.Canceled, errors.New("offline")} {
		res, err := transport.RoundTrip(httptest.NewRequest("GET", "/private-project", nil))
		if !errors.Is(err, failure) || (err == nil && res.StatusCode != 503) {
			t.Fatalf("transport changed response: %v %v", res, err)
		}
	}
	m.recordReconcile(time.Second, nil)
	success := get(ops, "/metrics", 200)
	m.recordReconcile(time.Second, context.DeadlineExceeded)
	metrics := get(ops, "/metrics", 200)
	for line := range strings.SplitSeq(success, "\n") {
		if strings.HasPrefix(line, "allure_hub_reconcile_last_success_timestamp_seconds ") && (!strings.Contains(metrics, line) || strings.HasSuffix(line, " 0")) {
			t.Errorf("last success missing or changed after failed pass: %s", line)
		}
	}
	for _, sample := range []string{
		`allure_hub_build_info{revision="`,
		`allure_hub_storage_requests_total{code="503"} 1`,
		`allure_hub_storage_requests_total{code="timeout"} 1`,
		`allure_hub_storage_requests_total{code="canceled"} 1`,
		`allure_hub_storage_requests_total{code="error"} 1`,
		"allure_hub_storage_request_duration_seconds_count 4",
		`allure_hub_reconcile_runs_total{result="success"} 1`,
		`allure_hub_reconcile_runs_total{result="error"} 1`,
		"allure_hub_reconcile_duration_seconds_count 2",
		"allure_hub_reconcile_last_success_timestamp_seconds ",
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
