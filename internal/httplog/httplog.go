// Package httplog writes one structured log line per HTTP request.
package httplog

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

type entryKey struct{}

// entry collects attributes that handlers add while serving a request.
type entry struct{ attrs []any }

// Add attaches attributes, such as the signed-in user, to the request's log line.
func Add(r *http.Request, attrs ...any) {
	if e, ok := r.Context().Value(entryKey{}).(*entry); ok {
		e.attrs = append(e.attrs, attrs...)
	}
}

// Handler logs each request served by next. Successful reads are debug-level so health checks
// and report file reads do not flood the log; changes and failures are always logged.
func Handler(server string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		e := &entry{}
		rec := &recorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), entryKey{}, e)))

		level := slog.LevelInfo
		switch {
		case rec.status >= 500:
			level = slog.LevelError
		case rec.status >= 400:
			level = slog.LevelWarn
		case r.Method == http.MethodGet || r.Method == http.MethodHead:
			level = slog.LevelDebug
		}
		// The query is left out: upload paths are harmless, but query strings are client-controlled.
		attrs := append([]any{
			"server", server, "method", r.Method, "path", r.URL.Path, "status", rec.status,
			"bytes", rec.bytes, "duration", time.Since(start), "remote", r.RemoteAddr,
		}, e.attrs...)
		slog.Log(r.Context(), level, "http request", attrs...)
	})
}

type recorder struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (r *recorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Write(b []byte) (int, error) {
	n, err := r.ResponseWriter.Write(b)
	r.bytes += int64(n)
	return n, err
}

// Unwrap lets http.ResponseController reach Flush and deadlines, which the report proxy uses.
func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
