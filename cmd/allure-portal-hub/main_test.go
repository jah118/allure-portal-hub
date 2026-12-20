package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"allure-portal-hub/internal/config"
)

func TestHealthcheckUsesListen(t *testing.T) {
	if os.Getenv("ALLURE_PORTAL_HUB_HEALTH_TEST") == "1" {
		flag.CommandLine = flag.NewFlagSet("allure-portal-hub", flag.ExitOnError)
		os.Args = []string{"allure-portal-hub", "-healthcheck"}
		main()
		return
	}
	for _, status := range []int{200, 503} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/healthz" {
					t.Errorf("wrong health path: %s", r.URL.Path)
				}
				calls.Add(1)
				w.WriteHeader(status)
			}))
			defer server.Close()
			executable, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(executable, "-test.run=^TestHealthcheckUsesListen$")
			cmd.Env = append(os.Environ(), "ALLURE_PORTAL_HUB_HEALTH_TEST=1", "LISTEN="+strings.TrimPrefix(server.URL, "http://"))
			out, err := cmd.CombinedOutput()
			if (err == nil) != (status == 200) || calls.Load() != 1 {
				t.Fatalf("status=%d calls=%d error=%v output=%s", status, calls.Load(), err, out)
			}
		})
	}
}

func TestHealthcheckInProcess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))

	// A wildcard listener is probed on loopback.
	t.Setenv("LISTEN", "0.0.0.0:"+port)
	if err := healthcheck(); err != nil {
		t.Fatalf("healthy portal: %v", err)
	}
	t.Setenv("LISTEN", "not-an-address")
	if err := healthcheck(); err == nil {
		t.Fatal("invalid LISTEN was accepted")
	}
	// A listener that drops every connection keeps its port reserved for the transport-failure case.
	dead, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dead.Close() }()
	go func() {
		for {
			conn, err := dead.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	t.Setenv("LISTEN", dead.Addr().String())
	if err := healthcheck(); err == nil {
		t.Fatal("unreachable portal reported healthy")
	}
}

func TestRunRejectsInvalidConfig(t *testing.T) {
	t.Setenv("LOG_FORMAT", "xml")
	if err := run(); err == nil || !strings.Contains(err.Error(), "LOG_FORMAT") {
		t.Fatalf("run accepted an invalid config: %v", err)
	}
}

func TestRunRejectsBusyPortBeforeTouchingData(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = busy.Close() }()

	dir := t.TempDir()
	active := filepath.Join(dir, "upload-active")
	if err = os.WriteFile(active, []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{
		"DATA_DIR": dir, "LISTEN": "127.0.0.1:0", "REPORT_LISTEN": busy.Addr().String(), "METRICS_LISTEN": "",
		"BASE_URL": "http://portal.test", "REPORT_BASE_URL": "http://reports.test",
		"STORAGE_URL": "http://storage.test", "STORAGE_BOOTSTRAP_TOKEN": strings.Repeat("b", 32),
		"ADMIN_PASSWORD": "correct horse battery staple", "LOG_FORMAT": "text", "LOG_LEVEL": "error",
	} {
		t.Setenv(key, value)
	}
	// run replaces the default logger.
	logger := slog.Default()
	t.Cleanup(func() { slog.SetDefault(logger) })
	done := make(chan error, 1)
	go func() { done <- run() }()
	select {
	case err = <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("run did not stop after a listener failed")
	}
	// Only the occupied report address fails with a listen error; a Storage or database failure would not.
	var listenErr *net.OpError
	if !errors.As(err, &listenErr) || listenErr.Op != "listen" || listenErr.Addr.String() != busy.Addr().String() {
		t.Fatalf("run did not stop on the report listener: %v", err)
	}
	if _, statErr := os.Stat(active); statErr != nil {
		t.Fatalf("removed another instance's upload: %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "portal.sqlite")); !os.IsNotExist(statErr) {
		t.Fatalf("unexpected database: %v", statErr)
	}
}

func TestPrepareDataDir(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, "upload-stale")
	if err := os.WriteFile(stale, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := prepareDataDir(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale upload survived: %v", err)
	}
}

func TestNewLoggerFormats(t *testing.T) {
	c := config.Defaults()
	if _, ok := newLogger(c).Handler().(*slog.JSONHandler); !ok {
		t.Fatal("default logger is not JSON")
	}
	c.LogFormat = "text"
	if _, ok := newLogger(c).Handler().(*slog.TextHandler); !ok {
		t.Fatal("text logger is not text")
	}
}

func TestShutdownDrainsBothOriginsTogether(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	servers := map[string]*http.Server{}
	started := make(chan struct{}, 2)
	draining := make(chan struct{}, 2)
	release := make(chan struct{})
	results := make(chan error, 2)
	for _, name := range []string{"portal", "reports"} {
		ts := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			started <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
			}
		}))
		t.Cleanup(ts.Close)
		servers[name] = ts.Config
		ts.Config.RegisterOnShutdown(func() { draining <- struct{}{} })
		go func() {
			resp, err := ts.Client().Get(ts.URL)
			if err == nil {
				_ = resp.Body.Close()
			}
			results <- err
		}()
	}
	waitBoth := func(ch chan struct{}) {
		t.Helper()
		for range 2 {
			select {
			case <-ch:
			case <-ctx.Done():
				t.Fatal("both origins must start draining before either finishes")
			}
		}
	}
	waitBoth(started)
	done := make(chan struct{})
	go func() { shutdownServers(ctx, servers); close(done) }()
	waitBoth(draining)
	close(release)
	<-done
	for range 2 {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
}
