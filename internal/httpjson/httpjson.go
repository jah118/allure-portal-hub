// Package httpjson writes and reads the JSON bodies shared by the portal and report origins.
package httpjson

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
)

const contentType = "Content-Type"

// MaxBody is the default request body limit for JSON endpoints.
const MaxBody = 1 << 20

// Write sends data as a JSON response. Encoding happens first, so a value that cannot be encoded
// becomes a 500 instead of a truncated success. Write errors mean the client went away.
func Write(w http.ResponseWriter, status int, data any) {
	body, err := json.Marshal(data)
	if err != nil {
		slog.Error("encode JSON response", "error", err)
		status, body = http.StatusInternalServerError, []byte(`{"error":"internal error"}`)
	}
	w.Header().Set(contentType, "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(body, '\n'))
}

// Error sends {"error": msg}.
func Error(w http.ResponseWriter, status int, msg string) {
	Write(w, status, map[string]string{"error": msg})
}

// Decode reads exactly one JSON value of at most limit bytes into dst, answering 400 on failure.
func Decode(w http.ResponseWriter, r *http.Request, dst any, limit int64) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		Error(w, http.StatusBadRequest, "invalid or oversized JSON body")
		return false
	}
	var rest any
	if dec.Decode(&rest) != io.EOF {
		Error(w, http.StatusBadRequest, "exactly one JSON value is required")
		return false
	}
	return true
}

// StorageError reports a failed Storage call: Storage 4xx answers pass through, anything else is a retryable 502.
func StorageError(w http.ResponseWriter, status int, err error) {
	slog.Warn("storage request failed", "status", status, "error", err)
	if status >= 400 && status < 500 {
		Error(w, status, "storage rejected the request")
		return
	}
	Error(w, http.StatusBadGateway, "report storage unavailable; retry safely")
}

// Forward copies a successful Storage response to w and closes it.
func Forward(w http.ResponseWriter, res *http.Response, err error) {
	if err != nil {
		StorageError(w, 0, err)
		return
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= 400 {
		StorageError(w, res.StatusCode, fmt.Errorf("HTTP %d", res.StatusCode))
		return
	}
	if v := res.Header.Get(contentType); v != "" {
		w.Header().Set(contentType, v)
	}
	w.WriteHeader(res.StatusCode)
	_, _ = io.Copy(w, res.Body)
}
