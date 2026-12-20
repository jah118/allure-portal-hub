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
	"syscall"
	"time"

	"allure-portal-hub/internal/config"
	"allure-portal-hub/internal/httplog"
	"allure-portal-hub/internal/hub"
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
	defer res.Body.Close() // nothing was read; a close error cannot change the result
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
	slog.SetDefault(newLogger(c))
	if err = prepareDataDir(c.DataDir); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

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
	h, err := hub.New(ctx, c, s, up)
	if err != nil {
		return fmt.Errorf("initialize storage connection: %w", err)
	}

	servers := map[string]*http.Server{
		"portal":  newServer(c.Listen, httplog.Handler("portal", h.Portal()), 30*time.Second),
		"reports": newServer(c.ReportListen, httplog.Handler("reports", h.Reports()), 3*time.Minute),
	}
	if c.MetricsListen != "" {
		servers["metrics"] = newServer(c.MetricsListen, monitoring(s.DB, h.Ready, servers), 10*time.Second)
		slog.Info("monitoring enabled", "listen", c.MetricsListen)
	}
	errs := make(chan error, len(servers))
	for _, srv := range servers {
		go func() { errs <- srv.ListenAndServe() }()
	}
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		reconcileLoop(ctx, h)
	}()
	slog.Info("allure-portal-hub ready", "portal", c.BaseURL, "reports", c.ReportBaseURL,
		"listen", c.Listen, "reportListen", c.ReportListen, "dataDir", c.DataDir)

	select {
	case <-ctx.Done():
	case err = <-errs:
		stop()
	}
	slog.Info("allure-portal-hub shutting down")
	shutdown, cancel := context.WithTimeout(context.Background(), c.ShutdownTimeout)
	defer cancel()
	for name, srv := range servers {
		if err := srv.Shutdown(shutdown); err != nil {
			slog.Warn("graceful shutdown incomplete; closing connections", "server", name, "error", err)
			_ = srv.Close() // only reports listener errors, which Shutdown already surfaced
		}
	}
	<-workerDone
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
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
func reconcileLoop(ctx context.Context, h *hub.Hub) {
	ticker := time.NewTicker(h.Config.ReconcileInterval)
	defer ticker.Stop()
	for {
		workCtx, cancel := context.WithTimeout(ctx, h.Config.ReconcileTimeout)
		err := h.Reconcile(workCtx)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Warn("reconcile deferred", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
