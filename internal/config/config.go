// Package config loads the hub settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
)

type Config struct {
	DataDir               string        `env:"DATA_DIR"`
	Listen                string        `env:"LISTEN"`
	ReportListen          string        `env:"REPORT_LISTEN"`
	MetricsListen         string        `env:"METRICS_LISTEN"`
	BaseURL               string        `env:"BASE_URL"`
	ReportBaseURL         string        `env:"REPORT_BASE_URL"`
	StorageURL            string        `env:"STORAGE_URL"`
	StorageBootstrapToken string        `env:"STORAGE_BOOTSTRAP_TOKEN"`
	AdminUser             string        `env:"ADMIN_USER"`
	AdminPassword         string        `env:"ADMIN_PASSWORD"`
	MaxUploadBytes        int64         `env:"MAX_UPLOAD_BYTES"`
	LogLevel              slog.Level    `env:"LOG_LEVEL"`
	LogFormat             string        `env:"LOG_FORMAT"`
	ReconcileInterval     time.Duration `env:"RECONCILE_INTERVAL"`
	ReconcileTimeout      time.Duration `env:"RECONCILE_TIMEOUT"`
	ReconcileItemTimeout  time.Duration `env:"RECONCILE_ITEM_TIMEOUT"`
	DraftTTL              time.Duration `env:"DRAFT_TTL"`
	ShutdownTimeout       time.Duration `env:"SHUTDOWN_TIMEOUT"`
	SessionTTL            time.Duration `env:"SESSION_TTL"`
	// AnonymousProjects lets visitors without an account create a project and receive one token.
	AnonymousProjects bool `env:"ANONYMOUS_PROJECTS"`
	// AutoCreateProjects lets the administrators' shared token publish to any project and create missing ones.
	AutoCreateProjects bool `env:"AUTO_CREATE_PROJECTS"`
	SecureCookies      bool `env:"-"`
	// Version is the running build, shown in the portal footer.
	Version string `env:"-"`
}

// Defaults returns startup defaults without reading the environment or requiring secrets.
func Defaults() Config {
	return Config{
		DataDir: "data", Listen: ":8080", ReportListen: ":8081",
		BaseURL: "http://localhost:8080", ReportBaseURL: "http://localhost:8081",
		StorageURL: "http://localhost:3000", AdminUser: "admin",
		MaxUploadBytes: 262144000, LogLevel: slog.LevelInfo, LogFormat: "json",
		ReconcileInterval: time.Minute, ReconcileTimeout: 50 * time.Second,
		ReconcileItemTimeout: 5 * time.Second, DraftTTL: 24 * time.Hour,
		ShutdownTimeout: 20 * time.Second, SessionTTL: 12 * time.Hour,
	}
}

func Load() (Config, error) {
	c := Defaults()
	err := env.Parse(&c)
	if err != nil {
		return c, err
	}
	if c.MaxUploadBytes < 1 {
		return c, errors.New("MAX_UPLOAD_BYTES must be a positive integer")
	}
	if c.LogFormat != "json" && c.LogFormat != "text" {
		return c, errors.New("LOG_FORMAT must be json or text")
	}
	for _, setting := range []struct {
		name  string
		value time.Duration
	}{
		{"RECONCILE_INTERVAL", c.ReconcileInterval}, {"RECONCILE_TIMEOUT", c.ReconcileTimeout},
		{"RECONCILE_ITEM_TIMEOUT", c.ReconcileItemTimeout}, {"DRAFT_TTL", c.DraftTTL},
		{"SHUTDOWN_TIMEOUT", c.ShutdownTimeout},
	} {
		if setting.value <= 0 {
			return c, fmt.Errorf("%s must be a positive duration", setting.name)
		}
	}
	if c.SessionTTL < time.Second || c.SessionTTL%time.Second != 0 {
		return c, errors.New("SESSION_TTL must be a positive whole number of seconds")
	}
	if c.ReconcileItemTimeout > c.ReconcileTimeout || c.ReconcileTimeout >= c.ReconcileInterval {
		return c, errors.New("require RECONCILE_ITEM_TIMEOUT <= RECONCILE_TIMEOUT < RECONCILE_INTERVAL")
	}
	for _, origin := range []*string{&c.BaseURL, &c.ReportBaseURL, &c.StorageURL} {
		*origin, err = normalizeOrigin(*origin)
		if err != nil {
			return c, err
		}
	}
	if c.BaseURL == c.ReportBaseURL {
		return c, errors.New("portal and reports require different origins")
	}
	if c.StorageURL == c.ReportBaseURL || c.StorageURL == c.BaseURL {
		return c, errors.New("STORAGE_URL must point to the private upstream service")
	}
	if len(c.StorageBootstrapToken) < 32 {
		return c, errors.New("STORAGE_BOOTSTRAP_TOKEN must contain at least 32 bytes")
	}
	// Bootstrap validates ADMIN_PASSWORD only when creating the first administrator.
	c.SecureCookies = strings.HasPrefix(c.BaseURL, "https://")
	if c.SecureCookies {
		if !strings.HasPrefix(c.ReportBaseURL, "https://") {
			return c, errors.New("production reports require HTTPS")
		}
		a, _ := url.Parse(c.BaseURL)
		b, _ := url.Parse(c.ReportBaseURL)
		if strings.EqualFold(a.Hostname(), b.Hostname()) {
			return c, errors.New("production portal and reports require different hostnames")
		}
	}
	c.DataDir, err = filepath.Abs(c.DataDir)
	return c, err
}

func normalizeOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") {
		return "", fmt.Errorf("URLs must be http(s) origins without paths: %q", raw)
	}
	host := strings.ToLower(u.Hostname())
	if ip := net.ParseIP(host); ip != nil {
		host = ip.String()
	}
	port := u.Port()
	if port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil {
			return "", fmt.Errorf("invalid origin port: %q", raw)
		}
		port = strconv.FormatUint(n, 10)
		if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
			port = ""
		}
	}
	u.Host = host
	if port != "" {
		u.Host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		u.Host = "[" + host + "]"
	}
	u.Path = ""
	u.RawPath = ""
	return u.String(), nil
}
