package main

import (
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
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
