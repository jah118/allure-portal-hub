package storage

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmptyRawUploadSendsExplicitContentLength(t *testing.T) {
	type observed struct {
		header   string
		length   int64
		transfer []string
	}
	seen := make(chan observed, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		seen <- observed{r.Header.Get("Content-Length"), r.ContentLength, r.TransferEncoding}
		w.WriteHeader(200)
	}))
	defer upstream.Close()
	client := New(upstream.URL, "bootstrap", "http://reports.example")
	res, err := client.Request(context.Background(), http.MethodPut, "/api/assets?path=empty.txt", "project-token", io.LimitReader(strings.NewReader(""), 0), 0)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	request := <-seen
	if request.header != "0" || request.length != 0 || len(request.transfer) != 0 {
		t.Fatalf("empty upload must have Content-Length: 0, got header=%q length=%d transfer=%v", request.header, request.length, request.transfer)
	}
}
