package publication

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"allure-portal-hub/internal/model"
)

// Metrics belongs to one running hub. Only fixed labels are exposed. A nil *Metrics records nothing,
// so callers need no check when monitoring is disabled.
type Metrics struct {
	published prometheus.Counter
	duration  prometheus.Histogram
	failures  *prometheus.CounterVec
	uploads   *prometheus.CounterVec
	bytes     *prometheus.CounterVec
	size      *prometheus.HistogramVec
	inFlight  *prometheus.GaugeVec
	projects  prometheus.Gauge
	reports   *prometheus.GaugeVec
}

func NewMetrics(reg prometheus.Registerer) *Metrics {
	m := &Metrics{
		published: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "allure_hub_publications_total", Help: "Reports committed as ready, including recovered completions.",
		}),
		duration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name: "allure_hub_publication_duration_seconds", Help: "Seconds from first report reservation to ready, including retries.",
			Buckets: []float64{1, 5, 10, 30, 60, 120, 300, 900, 3600, 21600, 86400},
		}),
		failures: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "allure_hub_publication_errors_total", Help: "Failed publication attempts by stage, including retries.",
		}, []string{"stage"}),
		uploads: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "allure_hub_uploads_total", Help: "Authenticated file upload attempts.",
		}, []string{"type", "result"}),
		bytes: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "allure_hub_upload_bytes_total", Help: "Bytes in successful file uploads.",
		}, []string{"type"}),
		size: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "allure_hub_upload_size_bytes", Help: "Size of successful file uploads.",
			Buckets: prometheus.ExponentialBuckets(1024, 4, 10),
		}, []string{"type"}),
		inFlight: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "allure_hub_uploads_in_flight", Help: "Authenticated file uploads in progress.",
		}, []string{"type"}),
		projects: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "allure_hub_projects", Help: "Registered projects at the start of the latest repair pass.",
		}),
		reports: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "allure_hub_reports", Help: "Active reports at the start of the latest repair pass.",
		}, []string{"state"}),
	}
	// Export zeros before the first event so rate queries see the first increase.
	for _, stage := range []string{"draft", "upload", "complete"} {
		m.failures.WithLabelValues(stage)
	}
	for _, kind := range []string{"asset", "report"} {
		m.uploads.WithLabelValues(kind, "success")
		m.uploads.WithLabelValues(kind, "error")
		m.bytes.WithLabelValues(kind)
		m.size.WithLabelValues(kind)
		m.inFlight.WithLabelValues(kind)
	}
	reg.MustRegister(m.published, m.duration, m.failures, m.uploads, m.bytes, m.size, m.inFlight, m.projects, m.reports)
	return m
}

func (m *Metrics) snapshot(projects int, runs []model.Run) {
	if m == nil {
		return
	}
	m.projects.Set(float64(projects))
	counts := make(map[string]int)
	for _, run := range runs {
		counts[run.State]++
	}
	for _, state := range []string{model.StateDraft, model.StateCompleting, model.StateReady, model.StateFailed, model.StateDeleting} {
		m.reports.WithLabelValues(state).Set(float64(counts[state]))
	}
}

func (m *Metrics) completion(created int64, err error) {
	if m == nil {
		return
	}
	if err != nil {
		m.failures.WithLabelValues("complete").Inc()
		return
	}
	m.published.Inc()
	m.duration.Observe(float64(max(0, time.Now().Unix()-created)))
}

func (m *Metrics) DraftFailed() {
	if m == nil {
		return
	}
	m.failures.WithLabelValues("draft").Inc()
}

// BeginUpload covers staging, validation and forwarding, including early returns.
func (m *Metrics) BeginUpload(draft bool) func(bool, int64) {
	if m == nil {
		return func(bool, int64) {
			// Monitoring is disabled.
		}
	}
	kind := "asset"
	if draft {
		kind = "report"
	}
	active := m.inFlight.WithLabelValues(kind)
	active.Inc()
	return func(ok bool, size int64) {
		active.Dec()
		if !ok {
			m.uploads.WithLabelValues(kind, "error").Inc()
			m.failures.WithLabelValues("upload").Inc()
			return
		}
		m.uploads.WithLabelValues(kind, "success").Inc()
		m.bytes.WithLabelValues(kind).Add(float64(size))
		m.size.WithLabelValues(kind).Observe(float64(size))
	}
}
