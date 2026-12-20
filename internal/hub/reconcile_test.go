package hub

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"allure-portal-hub/internal/model"
)

func mustRun(t *testing.T, h *Hub, id string) model.Run {
	t.Helper()
	r, err := h.Store.Run(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestReadyReportProbeDoesNotBlockPublishingOrResurrectDeletion(t *testing.T) {
	h, _, _ := testHub(t)
	ctx := context.Background()
	token := credential(t, h, "one")
	create(t, h, token, "slow-probe")
	if err := h.Store.FinishCompletion(ctx, "slow-probe"); err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	h.Storage.HTTP.Transport = completionTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/slow-probe" {
			close(started)
			<-release
			return &http.Response{StatusCode: 404, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`)), Request: r}, nil
		}
		return http.DefaultTransport.RoundTrip(r)
	})
	done := make(chan error, 1)
	go func() { done <- h.Reconcile(ctx) }()
	<-started
	published := make(chan int, 1)
	go func() {
		w := request(h.Reports(), "POST", "/api/reports", token, []byte(`{"reportUuid":"during-probe","branch":"main"}`))
		published <- w.Code
	}()
	select {
	case status := <-published:
		if status != 200 {
			t.Errorf("publish during probe: %d", status)
		}
	case <-time.After(time.Second):
		close(release)
		<-done
		<-published
		t.Fatal("a slow readiness probe blocked publication")
	}
	unlock := h.Publication.Exclusive()
	err := h.Publication.DeleteRun(ctx, mustRun(t, h, "slow-probe"))
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if r := mustRun(t, h, "slow-probe"); r.State != "deleted" {
		t.Fatalf("stale probe overwrote deletion: %s", r.State)
	}
}

func TestPendingCompletionFailureDoesNotBlockLaterRetention(t *testing.T) {
	for _, status := range []int{http.StatusServiceUnavailable, http.StatusNotFound} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			h, f, _ := testHub(t)
			ctx := context.Background()
			token := credential(t, h, "one")
			create(t, h, token, "first-pending")
			create(t, h, token, "later-ready")
			payload := json.RawMessage(`{"historyPoint":{"uuid":"first-pending"}}`)
			if err := h.Store.BeginCompletion(ctx, "first-pending", payload); err != nil {
				t.Fatal(err)
			}
			if w := request(h.Reports(), "POST", "/api/reports/later-ready/complete", token, []byte(`{"historyPoint":{"uuid":"later-ready"}}`)); w.Code != 200 {
				t.Fatal(w.Code, w.Body)
			}
			delete(f.completed, "later-ready")
			h.Storage.HTTP.Transport = completionTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path == "/api/reports/first-pending/complete" {
					return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`)), Request: r}, nil
				}
				return http.DefaultTransport.RoundTrip(r)
			})
			if err := h.Reconcile(ctx); err == nil {
				t.Fatal("pending completion failure was not returned")
			}
			pending, err := h.Store.Run(ctx, "first-pending")
			if err != nil || pending.State != "completing" {
				t.Fatal("pending intent was lost", pending.State, err)
			}
			saved, err := h.Store.Completion(ctx, "first-pending")
			if err != nil || string(saved) != string(payload) {
				t.Fatal("pending history payload changed", string(saved), err)
			}
			later, err := h.Store.Run(ctx, "later-ready")
			if err != nil || later.State != "expired" {
				t.Fatal("unrelated native retention was blocked", later.State, err)
			}
		})
	}
}

func TestReconcileStopsReplayingWhenContextIsCanceled(t *testing.T) {
	h, _, _ := testHub(t)
	token := credential(t, h, "one")
	for _, id := range []string{"first-pending", "second-pending"} {
		create(t, h, token, id)
		if err := h.Store.BeginCompletion(context.Background(), id, json.RawMessage(`{"historyPoint":{}}`)); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	secondRequests := 0
	h.Storage.HTTP.Transport = completionTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/api/reports/first-pending/complete" {
			cancel()
			return nil, context.Canceled
		}
		if r.URL.Path == "/api/reports/second-pending/complete" {
			secondRequests++
		}
		return http.DefaultTransport.RoundTrip(r)
	})
	if err := h.Reconcile(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation was not reported", err)
	}
	if secondRequests != 0 {
		t.Fatal("canceled pass continued publishing other reports")
	}
	second, err := h.Store.Run(context.Background(), "second-pending")
	if err != nil {
		t.Fatal(err)
	}
	if second.State != "completing" {
		t.Fatal("later intent was changed after cancellation", second.State)
	}
}

// A pending completion is dropped only when it is past the draft TTL and Storage no longer has
// the report; a fresh one, or a Storage outage, keeps it for a later retry.
func TestStaleCompletionCleanup(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stale  bool
		status int
		want   string
	}{
		{"stale and gone", true, http.StatusNotFound, model.StateDeleted},
		{"stale during outage", true, http.StatusServiceUnavailable, model.StateCompleting},
		{"fresh and gone", false, http.StatusNotFound, model.StateCompleting},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _, _ := testHub(t)
			ctx := context.Background()
			create(t, h, credential(t, h, "one"), "pending")
			if err := h.Store.BeginCompletion(ctx, "pending", json.RawMessage(`{"historyPoint":{}}`)); err != nil {
				t.Fatal(err)
			}
			if tc.stale {
				if _, err := h.Store.DB.ExecContext(ctx, "UPDATE reports SET updated_at=? WHERE id='pending'", time.Now().Add(-25*time.Hour).Unix()); err != nil {
					t.Fatal(err)
				}
			}
			var calls atomic.Int32
			h.Storage.HTTP.Transport = completionTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path == "/api/reports/pending/complete" {
					calls.Add(1)
					return &http.Response{StatusCode: tc.status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`)), Request: r}, nil
				}
				return http.DefaultTransport.RoundTrip(r)
			})
			_ = h.Reconcile(ctx) // a failed retry is reported as an error; the state is what matters here
			if calls.Load() == 0 {
				t.Fatal("reconciliation did not retry the completion")
			}
			if state := mustRun(t, h, "pending").State; state != tc.want {
				t.Fatalf("state: %s, want %s", state, tc.want)
			}
		})
	}
}
