package httpjson

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Storage 4xx answers reach CI as they are; anything else becomes a retryable 502.
func TestStorageErrorStatus(t *testing.T) {
	for status, want := range map[int]int{0: 502, 399: 502, 400: 400, 404: 404, 499: 499, 500: 502, 503: 502} {
		w := httptest.NewRecorder()
		StorageError(w, status, errors.New("upstream"))
		if w.Code != want {
			t.Errorf("StorageError(%d) = %d, want %d", status, w.Code, want)
		}
	}
}

func TestForward(t *testing.T) {
	upstream := func(status int, contentType, body string) *http.Response {
		h := http.Header{}
		if contentType != "" {
			h.Set("Content-Type", contentType)
		}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body))}
	}

	w := httptest.NewRecorder()
	Forward(w, upstream(201, "text/plain", "made"), nil)
	if w.Code != 201 || w.Body.String() != "made" || w.Header().Get("Content-Type") != "text/plain" {
		t.Fatalf("success: %d %q %q", w.Code, w.Body, w.Header().Get("Content-Type"))
	}

	w = httptest.NewRecorder()
	Forward(w, upstream(200, "", "plain"), nil)
	if w.Code != 200 || w.Body.String() != "plain" {
		t.Fatalf("success without a content type: %d %q", w.Code, w.Body)
	}

	// An upstream error body is not passed through, so Storage internals stay hidden.
	w = httptest.NewRecorder()
	Forward(w, upstream(400, "text/plain", "secret detail"), nil)
	if w.Code != 400 || strings.Contains(w.Body.String(), "secret detail") {
		t.Fatalf("4xx: %d %q", w.Code, w.Body)
	}

	w = httptest.NewRecorder()
	// Forward checks err before res, as clients return a nil response with an error.
	//goland:noinspection GoMaybeNil
	Forward(w, nil, errors.New("connection refused"))
	if w.Code != http.StatusBadGateway {
		t.Fatalf("transport error: %d", w.Code)
	}
}
