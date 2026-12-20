package main

import (
	"database/sql"
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// monitoring instruments only the public servers. Scrapes and probes stay off both origins.
func monitoring(db *sql.DB, ready http.HandlerFunc, servers map[string]*http.Server) http.Handler {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		collectors.NewDBStatsCollector(db, "portal"),
	)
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
			Buckets:     []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60, 180},
		}, nil)
		active := prometheus.NewGauge(prometheus.GaugeOpts{
			Name:        "allure_hub_http_requests_in_flight",
			Help:        "HTTP requests currently being served.",
			ConstLabels: labels,
		})
		reg.MustRegister(requests, duration, active)
		srv.Handler = promhttp.InstrumentHandlerCounter(requests, srv.Handler)
		srv.Handler = promhttp.InstrumentHandlerDuration(duration, srv.Handler)
		srv.Handler = promhttp.InstrumentHandlerInFlight(active, srv.Handler)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /readyz", ready)
	return mux
}
