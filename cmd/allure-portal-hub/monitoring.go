package main

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"runtime/debug"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"allure-portal-hub/internal/httpjson"
)

// Release images set these at link time. Standalone builds use Go's VCS metadata.
var version, revision string

var requestBuckets = []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60, 180}

func buildInfo() (v, rev string) {
	v, rev = version, revision
	if info, ok := debug.ReadBuildInfo(); ok {
		if v == "" && info.Main.Version != "(devel)" {
			v = info.Main.Version
		}
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" && rev == "" {
				rev = setting.Value
			}
		}
	}
	if v == "" {
		v = "dev"
	}
	if rev == "" {
		rev = "unknown"
	}
	return v, rev
}

type monitor struct {
	reg         *prometheus.Registry
	runs        *prometheus.CounterVec
	duration    prometheus.Histogram
	lastSuccess prometheus.Gauge
}

func newMonitor(db *sql.DB) *monitor {
	v, rev := buildInfo()
	reg := prometheus.NewRegistry()
	m := &monitor{
		reg: reg,
		runs: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "allure_hub_reconcile_runs_total", Help: "Completed background repair passes.",
		}, []string{"result"}),
		duration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name: "allure_hub_reconcile_duration_seconds", Help: "Time spent on background repair passes.",
			Buckets: []float64{.01, .1, 1, 5, 10, 30, 60, 120, 300},
		}),
		lastSuccess: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "allure_hub_reconcile_last_success_timestamp_seconds", Help: "Unix time of the last successful repair pass, or zero before the first success.",
		}),
	}
	reg.MustRegister(
		m.runs, m.duration, m.lastSuccess,
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name: "allure_hub_build_info", Help: "Hub version and source revision.",
			ConstLabels: prometheus.Labels{"version": v, "revision": rev},
		}, func() float64 { return 1 }),
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		collectors.NewDBStatsCollector(db, "portal"),
	)
	return m
}

func (m *monitor) recordReconcile(elapsed time.Duration, err error) {
	result := "success"
	if err != nil {
		result = "error"
	} else {
		m.lastSuccess.SetToCurrentTime()
	}
	m.runs.WithLabelValues(result).Inc()
	m.duration.Observe(elapsed.Seconds())
}

// Measure through response headers for both API calls and streamed report reads.
func (m *monitor) storageTransport(next http.RoundTripper) http.RoundTripper {
	requests := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "allure_hub_storage_requests_total", Help: "Storage requests by HTTP status or transport failure.",
	}, []string{"code"})
	duration := prometheus.NewHistogram(prometheus.HistogramOpts{
		Name: "allure_hub_storage_request_duration_seconds", Help: "Time to Storage response headers or transport failure.",
		Buckets: requestBuckets,
	})
	m.reg.MustRegister(requests, duration)
	return promhttp.RoundTripperFunc(func(r *http.Request) (*http.Response, error) {
		start := time.Now()
		resp, err := next.RoundTrip(r)
		duration.Observe(time.Since(start).Seconds())
		code := "error"
		var netErr net.Error
		switch {
		case err == nil:
			code = strconv.Itoa(resp.StatusCode)
		case errors.Is(err, context.Canceled):
			code = "canceled"
		case errors.As(err, &netErr) && netErr.Timeout():
			code = "timeout"
		}
		requests.WithLabelValues(code).Inc()
		return resp, err
	})
}

// Scrapes and probes stay off both public origins.
func (m *monitor) handler(ctx context.Context, ready func(context.Context) error, servers map[string]*http.Server) http.Handler {
	for name, srv := range servers {
		labels := prometheus.Labels{"server": name}
		requests := prometheus.NewCounterVec(prometheus.CounterOpts{
			Name:        "allure_hub_http_requests_total",
			Help:        "Completed HTTP requests.",
			ConstLabels: labels,
		}, []string{"code", "method"})
		duration := prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:        "allure_hub_http_request_duration_seconds",
			Help:        "Time serving HTTP requests including streaming.",
			ConstLabels: labels,
			Buckets:     requestBuckets,
		}, nil)
		active := prometheus.NewGauge(prometheus.GaugeOpts{
			Name:        "allure_hub_http_requests_in_flight",
			Help:        "HTTP requests currently being served.",
			ConstLabels: labels,
		})
		m.reg.MustRegister(requests, duration, active)
		srv.Handler = promhttp.InstrumentHandlerCounter(requests, srv.Handler)
		srv.Handler = promhttp.InstrumentHandlerDuration(duration, srv.Handler)
		srv.Handler = promhttp.InstrumentHandlerInFlight(active, srv.Handler)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(m.reg, promhttp.HandlerOpts{}))
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if ctx.Err() != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if err := ready(r.Context()); err != nil {
			httpjson.Error(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		// Shutdown may have started while Storage was answering the probe.
		if ctx.Err() != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		httpjson.Write(w, http.StatusOK, map[string]bool{"ok": true})
	})
	return mux
}
