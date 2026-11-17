package hub

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"allure-portal-hub/internal/storage"
	"allure-portal-hub/internal/store"
)

func TestDeletingProjectDoesNotProbeReport(t *testing.T) {
	h, f, _ := testHub(t)
	ctx := context.Background()
	token := credential(t, h, "one")
	create(t, h, token, "delete-ready")
	f.completed["delete-ready"] = true
	if err := h.Store.FinishCompletion(ctx, "delete-ready"); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.MarkProjectDeleting(ctx, "one"); err != nil {
		t.Fatal(err)
	}
	h.Storage.HTTP.Transport = completionTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/delete-ready" {
			t.Error("project deletion must not depend on the report entrypoint")
			return &http.Response{StatusCode: 503, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`)), Request: r}, nil
		}
		return http.DefaultTransport.RoundTrip(r)
	})
	if err := h.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Store.Project(ctx, "one"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("project deletion did not finish", err)
	}
}

func TestReconcileResumesAfterDeadline(t *testing.T) {
	for _, slow := range []string{"probe", "project"} {
		t.Run(slow, func(t *testing.T) {
			h, _, _ := testHub(t)
			token := credential(t, h, "one")
			create(t, h, token, "slow-ready")
			if err := h.Store.FinishCompletion(context.Background(), "slow-ready"); err != nil {
				t.Fatal(err)
			}
			create(t, h, token, "abandoned")
			if _, err := h.Store.DB.Exec("UPDATE reports SET updated_at=? WHERE id='abandoned'", time.Now().Add(-25*time.Hour).Unix()); err != nil {
				t.Fatal(err)
			}
			// The slow request ends its pass itself, so no wall-clock deadline can also cut off
			// the fast items on a loaded machine.
			var endPass context.CancelFunc
			h.Storage.HTTP.Transport = completionTransport(func(r *http.Request) (*http.Response, error) {
				if (slow == "probe" && r.URL.Path == "/slow-ready") || (slow == "project" && r.URL.Path == "/api/projects/main-branch") {
					endPass()
					<-r.Context().Done()
					return nil, r.Context().Err()
				}
				return http.DefaultTransport.RoundTrip(r)
			})
			for i := 0; i < 5 && mustRun(t, h, "abandoned").State != "deleted"; i++ {
				var ctx context.Context
				ctx, endPass = context.WithCancel(context.Background())
				err := h.Reconcile(ctx)
				endPass()
				if err != nil && !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			}
			if r := mustRun(t, h, "abandoned"); r.State != "deleted" {
				t.Fatal("later cleanup was starved", r.State)
			}
		})
	}
}

func TestManagementTokenRenewsForDeletionAndRecovery(t *testing.T) {
	for _, operation := range []string{"delete", "complete"} {
		t.Run(operation, func(t *testing.T) {
			h, _, _ := testHub(t)
			ctx := context.Background()
			token := credential(t, h, "one")
			create(t, h, token, "renew-management")
			old := h.Storage.ManagementToken
			if operation == "complete" {
				if err := h.Store.BeginCompletion(ctx, "renew-management", json.RawMessage(`{"historyPoint":{}}`)); err != nil {
					t.Fatal(err)
				}
			} else if err := h.Store.MarkProjectDeleting(ctx, "one"); err != nil {
				t.Fatal(err)
			}
			mintCalls := 0
			denyMint := true
			h.Storage.HTTP.Transport = completionTransport(func(r *http.Request) (*http.Response, error) {
				status := 0
				if r.Header.Get("Authorization") == "Bearer "+old {
					status = 401
				}
				if r.URL.Path == "/api/token" {
					mintCalls++
					if denyMint {
						status = 503
					}
				}
				if status != 0 {
					return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`)), Request: r}, nil
				}
				return http.DefaultTransport.RoundTrip(r)
			})
			if err := h.Reconcile(ctx); err == nil {
				t.Fatal("failed renewal must not be reported as success")
			}
			if h.Storage.ManagementToken != old {
				t.Fatal("failed renewal replaced the stored credential")
			}
			denyMint = false
			if err := h.Reconcile(ctx); err != nil {
				t.Fatal(err)
			}
			if h.Storage.ManagementToken == old || mintCalls != 2 {
				t.Fatal("management credential was not renewed once per rejected operation", mintCalls)
			}
			want := "ready"
			if operation == "delete" {
				want = "deleted"
			}
			if operation == "complete" && mustRun(t, h, "renew-management").State != want {
				t.Fatal("completion did not recover")
			}
			if operation == "delete" {
				if _, err := h.Store.Project(ctx, "one"); !errors.Is(err, store.ErrNotFound) {
					t.Fatal("project deletion did not recover", err)
				}
			}
			restarted, err := New(ctx, h.Config, h.Store, storage.New(h.Config.StorageURL, h.Config.StorageBootstrapToken, h.Config.ReportBaseURL))
			if err != nil || restarted.Storage.ManagementToken != h.Storage.ManagementToken {
				t.Fatal("renewed credential did not survive restart", err)
			}
		})
	}
}
