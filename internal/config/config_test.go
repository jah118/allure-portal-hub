package config

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func configEnv(t *testing.T) {
	t.Helper()
	// Clear every config variable so the developer's shell cannot affect these cases.
	typ := reflect.TypeFor[Config]()
	for i := 0; i < typ.NumField(); i++ {
		if name := typ.Field(i).Tag.Get("env"); name != "-" {
			t.Setenv(name, "")
		}
	}
	t.Setenv("STORAGE_BOOTSTRAP_TOKEN", strings.Repeat("s", 32))
}

func TestDefaultsAndOverrides(t *testing.T) {
	configEnv(t)
	want := Defaults()
	want.DataDir, _ = filepath.Abs(want.DataDir)
	want.StorageBootstrapToken = strings.Repeat("s", 32)
	got, err := Load()
	if err != nil || got != want {
		t.Fatalf("defaults: %+v %v", got, err)
	}
	for name, value := range map[string]string{
		"RECONCILE_INTERVAL": "2m", "RECONCILE_TIMEOUT": "90s", "RECONCILE_ITEM_TIMEOUT": "3s",
		"DRAFT_TTL": "48h", "SHUTDOWN_TIMEOUT": "10s", "SESSION_TTL": "90s",
		"MAX_UPLOAD_BYTES": "1234", "LOG_FORMAT": "text", "LOG_LEVEL": "debug",
		"ANONYMOUS_PROJECTS": "true", "AUTO_CREATE_PROJECTS": "true",
	} {
		t.Setenv(name, value)
	}
	got, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.ReconcileInterval != 2*time.Minute || got.ReconcileTimeout != 90*time.Second ||
		got.ReconcileItemTimeout != 3*time.Second || got.DraftTTL != 48*time.Hour ||
		got.ShutdownTimeout != 10*time.Second || got.SessionTTL != 90*time.Second ||
		got.MaxUploadBytes != 1234 || got.LogFormat != "text" || got.LogLevel.String() != "DEBUG" ||
		!got.AnonymousProjects || !got.AutoCreateProjects {
		t.Fatalf("overrides ignored: %+v", got)
	}
}

func TestInvalidLifecycleSettings(t *testing.T) {
	for _, tc := range []struct{ name, value string }{
		{"RECONCILE_INTERVAL", "0s"}, {"RECONCILE_TIMEOUT", "-1s"},
		{"RECONCILE_ITEM_TIMEOUT", "0s"}, {"DRAFT_TTL", "-1h"},
		{"SHUTDOWN_TIMEOUT", "0s"}, {"SESSION_TTL", "0s"}, {"SESSION_TTL", "500ms"},
		{"SESSION_TTL", "1500ms"}, {"DRAFT_TTL", "tomorrow"},
		{"RECONCILE_ITEM_TIMEOUT", "51s"}, {"RECONCILE_TIMEOUT", "1m"},
		{"MAX_UPLOAD_BYTES", "0"}, {"LOG_FORMAT", "xml"},
	} {
		t.Run(tc.name+"="+tc.value, func(t *testing.T) {
			configEnv(t)
			t.Setenv(tc.name, tc.value)
			if _, err := Load(); err == nil {
				t.Fatal("invalid lifecycle setting accepted")
			}
		})
	}
}

// The smallest valid values are accepted, so a limit check cannot drift by one unnoticed.
func TestLifecycleLimitsAreInclusive(t *testing.T) {
	for _, tc := range []map[string]string{
		{"MAX_UPLOAD_BYTES": "1"},
		{"SESSION_TTL": "1s"},
		{"RECONCILE_ITEM_TIMEOUT": "50s", "RECONCILE_TIMEOUT": "50s", "RECONCILE_INTERVAL": "1m"},
		{"RECONCILE_ITEM_TIMEOUT": "1s", "RECONCILE_TIMEOUT": "59s", "RECONCILE_INTERVAL": "1m"},
	} {
		t.Run(fmt.Sprint(tc), func(t *testing.T) {
			configEnv(t)
			for name, value := range tc {
				t.Setenv(name, value)
			}
			if _, err := Load(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestOriginsAndSecrets(t *testing.T) {
	t.Setenv("STORAGE_BOOTSTRAP_TOKEN", strings.Repeat("s", 32))
	t.Setenv("ADMIN_PASSWORD", "long-enough-password")
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("BASE_URL", "https://hub.example")
	t.Setenv("REPORT_BASE_URL", "https://reports.example")
	t.Setenv("STORAGE_URL", "http://storage:3000")
	if c, err := Load(); err != nil || !c.SecureCookies {
		t.Fatalf("valid deployment: %+v %v", c, err)
	}
	for _, report := range []string{"https://hub.example", "https://hub.example:8081", "http://reports.example", "https://reports.example/path", "https://user:secret@reports.example"} {
		t.Setenv("REPORT_BASE_URL", report)
		if _, err := Load(); err == nil {
			t.Fatalf("accepted unsafe report origin %s", report)
		}
	}
}

func TestCanonicalOrigins(t *testing.T) {
	t.Setenv("STORAGE_BOOTSTRAP_TOKEN", strings.Repeat("s", 32))
	t.Setenv("ADMIN_PASSWORD", "long-enough-password")
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("BASE_URL", "HTTPS://HUB.EXAMPLE:0443/")
	t.Setenv("REPORT_BASE_URL", "https://REPORTS.EXAMPLE:443")
	t.Setenv("STORAGE_URL", "HTTP://STORAGE:080/")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.BaseURL != "https://hub.example" || c.ReportBaseURL != "https://reports.example" || c.StorageURL != "http://storage" || !c.SecureCookies {
		t.Fatalf("origins were not canonicalized: %+v", c)
	}
	t.Setenv("BASE_URL", "http://LOCALHOST:080")
	t.Setenv("REPORT_BASE_URL", "http://localhost")
	if _, err = Load(); err == nil {
		t.Fatal("equivalent portal/report origins accepted")
	}
	for _, raw := range []string{"https://hub.example?", "https://hub.example#", "https://hub.example:65536", "https://hub.example/path", "https://hub.example//"} {
		if _, err = normalizeOrigin(raw); err == nil {
			t.Fatalf("invalid origin accepted: %s", raw)
		}
	}
	for raw, want := range map[string]string{"http://[0:0:0:0:0:0:0:1]:80/": "http://[::1]", "http://LOCALHOST:08081/": "http://localhost:8081"} {
		got, err := normalizeOrigin(raw)
		if err != nil || got != want {
			t.Fatalf("normalize %s: %s %v", raw, got, err)
		}
	}
}
