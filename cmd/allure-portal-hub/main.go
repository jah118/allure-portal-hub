// Command allure-portal-hub runs the Allure Portal Hub portal and report origins.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"allure-portal-hub/internal/config"
	"allure-portal-hub/internal/httplog"
	"allure-portal-hub/internal/hub"
	"allure-portal-hub/internal/publication"
	"allure-portal-hub/internal/storage"
	"allure-portal-hub/internal/store"
)

func main() {
	health := flag.Bool("healthcheck", false, "check the local portal and upstream")
	flag.Parse()
	if *health {
		if err := healthcheck(); err != nil {
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		slog.Error("allure-portal-hub stopped", "error", err)
		os.Exit(1)
	}
}

// healthcheck asks the local portal's /healthz; the container image has no curl.
func healthcheck() error {
	listen := os.Getenv("LISTEN")
	if listen == "" {
		listen = config.Defaults().Listen
	}
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		slog.Error("invalid health-check listener", "error", err)
		return err
	}
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	client := http.Client{Timeout: 5 * time.Second}
	res, err := client.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }() // nothing was read; a close error cannot change the result
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("health check returned HTTP %d", res.StatusCode)
	}
	return nil
}

func run() error {
	c, err := config.Load()
	if err != nil {
		return err
	}
	c.Version, _ = buildInfo()
	slog.SetDefault(newLogger(c))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Reserve every port before touching another instance's database or upload spools.
	addresses := map[string]string{"portal": c.Listen, "reports": c.ReportListen}
	if c.MetricsListen != "" {
		addresses["metrics"] = c.MetricsListen
	}
	listeners := make(map[string]net.Listener)
	defer func() {
		for _, ln := range listeners {
			_ = ln.Close()
		}
	}()
	for name, addr := range addresses {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			return fmt.Errorf("bind %s: %w", name, err)
		}
		listeners[name] = ln
	}
	if err = prepareDataDir(c.DataDir); err != nil {
		return err
	}

	s, err := store.Open(ctx, filepath.Join(c.DataDir, "portal.sqlite"))
	if err != nil {
		return err
	}
	defer func() {
		if err := s.DB.Close(); err != nil {
			slog.Error("close database", "error", err)
		}
	}()
	if err = s.Bootstrap(ctx, c.AdminUser, c.AdminPassword); err != nil {
		return err
	}
	up := storage.New(c.StorageURL, c.StorageBootstrapToken, c.ReportBaseURL)
	var metrics *monitor
	if c.MetricsListen != "" {
		metrics = newMonitor(s.DB)
		up.HTTP.Transport = metrics.storageTransport(http.DefaultTransport)
	}
	h, err := hub.New(ctx, c, s, up)
	if err != nil {
		return fmt.Errorf("initialize storage connection: %w", err)
	}

	servers := map[string]*http.Server{
		"portal":  newServer(c.Listen, httplog.Handler("portal", h.Portal()), 30*time.Second),
		"reports": newServer(c.ReportListen, httplog.Handler("reports", h.Reports()), 3*time.Minute),
	}
	if metrics != nil {
		h.Publication.Metrics = publication.NewMetrics(metrics.reg)
		servers["metrics"] = newServer(c.MetricsListen, metrics.handler(ctx, h.Ready, servers), 10*time.Second)
	}
	if ctx.Err() != nil {
		return nil
	}
	errs := make(chan error, len(servers))
	for name, srv := range servers {
		go func() { errs <- srv.Serve(listeners[name]) }()
	}
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		reconcileLoop(ctx, h, metrics)
	}()
	slog.Info("allure-portal-hub ready", "portal", c.BaseURL, "reports", c.ReportBaseURL,
		"listen", c.Listen, "reportListen", c.ReportListen, "metricsListen", c.MetricsListen, "dataDir", c.DataDir)

	select {
	case <-ctx.Done():
	case err = <-errs:
		stop()
	}
	slog.Info("allure-portal-hub shutting down")
	shutdown, cancel := context.WithTimeout(context.Background(), c.ShutdownTimeout)
	defer cancel()
	shutdownServers(shutdown, servers)
	<-workerDone
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func shutdownServers(ctx context.Context, servers map[string]*http.Server) {
	drain := func(name string, srv *http.Server) {
		if err := srv.Shutdown(ctx); err != nil {
			slog.Warn("graceful shutdown incomplete; closing connections", "server", name, "error", err)
			_ = srv.Close()
		}
	}
	var wg sync.WaitGroup
	for name, srv := range servers {
		if name != "metrics" {
			wg.Go(func() { drain(name, srv) })
		}
	}
	wg.Wait()
	// Keep probes and scrapes available until both public origins have drained.
	if srv := servers["metrics"]; srv != nil {
		drain("metrics", srv)
	}
}

// newLogger writes structured logs to stdout, as JSON by default for log collectors.
func newLogger(c config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: c.LogLevel}
	if c.LogFormat == "text" {
		return slog.New(slog.NewTextHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, opts))
}

// prepareDataDir creates the data directory and removes upload spools left by a crash.
func prepareDataDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "upload-") {
			if err = os.Remove(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

func newServer(addr string, handler http.Handler, readTimeout time.Duration) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       readTimeout,
		WriteTimeout:      3 * time.Minute,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}
}

// reconcileLoop repairs publication state at the configured interval until ctx ends.
func reconcileLoop(ctx context.Context, h *hub.Hub, metrics *monitor) {
	ticker := time.NewTicker(h.Config.ReconcileInterval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		start := time.Now()
		workCtx, cancel := context.WithTimeout(ctx, h.Config.ReconcileTimeout)
		err := h.Reconcile(workCtx)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if metrics != nil {
			metrics.recordReconcile(time.Since(start), err)
		}
		if err != nil {
			slog.Warn("reconcile deferred", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
