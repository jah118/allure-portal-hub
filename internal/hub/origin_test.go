package hub

import (
	"net/http/httptest"
	"strings"
	"testing"

	"allure-portal-hub/internal/config"
)

func TestBrowserOriginAfterConfigurationNormalization(t *testing.T) {
	t.Setenv("STORAGE_BOOTSTRAP_TOKEN", strings.Repeat("s", 32))
	t.Setenv("ADMIN_PASSWORD", "long-enough-password")
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("BASE_URL", "HTTPS://PORTAL.EXAMPLE:0443/")
	t.Setenv("REPORT_BASE_URL", "https://REPORTS.EXAMPLE:443")
	t.Setenv("STORAGE_URL", "http://storage:3000")
	c, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	h, _, _ := testHub(t)
	h.Config = c
	r := httptest.NewRequest("POST", c.BaseURL+"/login", strings.NewReader("username=owner&password=correct+horse+battery"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "https://portal.example")
	w := httptest.NewRecorder()
	h.Portal().ServeHTTP(w, r)
	if w.Code != 303 || w.Header().Get("Location") != "/admin" {
		t.Fatalf("browser login rejected: %d %s", w.Code, w.Body)
	}
	if cookies := w.Result().Cookies(); len(cookies) != 1 || !cookies[0].Secure {
		t.Fatal("HTTPS login did not set a secure session cookie")
	}
}
