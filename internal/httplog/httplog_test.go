package httplog

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandlerLogsStatusAndAddedAttributes(t *testing.T) {
	var out bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	h := Handler("portal", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Add(r, "user", "owner")
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte("hello"))
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/admin?secret=x", nil))

	var line map[string]any
	if err := json.Unmarshal(out.Bytes(), &line); err != nil {
		t.Fatal(err, out.String())
	}
	if line["level"] != "WARN" || line["status"] != float64(418) || line["bytes"] != float64(5) ||
		line["user"] != "owner" || line["path"] != "/admin" || line["server"] != "portal" {
		t.Fatalf("unexpected log line: %v", line)
	}
}
