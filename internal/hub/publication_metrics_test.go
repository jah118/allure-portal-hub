package hub

import (
	"net/http"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"allure-portal-hub/internal/publication"
)

func publicationScrape(h *Hub) func() string {
	reg := prometheus.NewRegistry()
	h.Publication.Metrics = publication.NewMetrics(reg)
	handler := promhttp.HandlerFor(reg, promhttp.HandlerOpts{})
	return func() string {
		return request(handler, "GET", "/metrics", "", nil).Body.String()
	}
}

func TestPublicationMetrics(t *testing.T) {
	h, f, _ := testHub(t)
	scrape := publicationScrape(h)
	token := credential(t, h, "one")
	send := func(method, path, body string, want int) {
		t.Helper()
		if w := request(h.Reports(), method, path, token, []byte(body)); w.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
	}
	const path = "/api/reports/private-id"
	f.mu.Lock()
	f.outage = true
	f.mu.Unlock()
	send("POST", "/api/reports", `{"reportUuid":"private-id","branch":"feature/one"}`, http.StatusBadGateway)
	f.mu.Lock()
	f.outage = false
	f.uploadStatus = 503
	f.mu.Unlock()
	create(t, h, token, "private-id")
	send("PUT", path+"/files?path=index.html", "failed", 502)
	f.mu.Lock()
	f.uploadStatus = 0
	f.failComplete = true
	f.mu.Unlock()
	send("PUT", path+"/files?path=index.html", "test", 200)
	send("PUT", "/api/assets?path=private.css", "css", 200)
	send("POST", path+"/complete", `{"historyPoint":{}}`, 502)
	f.mu.Lock()
	f.failComplete = false
	f.mu.Unlock()
	if err := h.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(scrape(), `allure_hub_reports{state="completing"} 1`) {
		t.Fatal("missing pending report in pre-repair snapshot")
	}
	// A repeated completion after repair must not count as another publication.
	send("POST", path+"/complete", `{"historyPoint":{}}`, 200)
	if err := h.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	metrics := scrape()
	for _, sample := range []string{
		"allure_hub_publications_total 1",
		"allure_hub_publication_duration_seconds_count 1",
		`allure_hub_publication_errors_total{stage="complete"} 1`,
		`allure_hub_publication_errors_total{stage="draft"} 1`,
		`allure_hub_publication_errors_total{stage="upload"} 1`,
		`allure_hub_upload_bytes_total{type="report"} 4`,
		`allure_hub_upload_size_bytes_count{type="report"} 1`,
		`allure_hub_upload_bytes_total{type="asset"} 3`,
		`allure_hub_uploads_total{result="error",type="report"} 1`,
		`allure_hub_uploads_total{result="success",type="asset"} 1`,
		"allure_hub_projects 2",
		`allure_hub_reports{state="ready"} 1`,
		`allure_hub_reports{state="completing"} 0`,
	} {
		if !strings.Contains(metrics, sample+"\n") {
			t.Errorf("missing %s", sample)
		}
	}
	if strings.Contains(metrics, "private") || strings.Contains(metrics, token) {
		t.Error("metrics include request data")
	}
}
