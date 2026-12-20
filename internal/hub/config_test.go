package hub

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"allure-portal-hub/internal/model"
	"allure-portal-hub/internal/publication"
)

func TestConfiguredReconcileItemTimeout(t *testing.T) {
	h, _, _ := testHub(t)
	credential(t, h, "one")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	svc, err := publication.New(ctx, h.Store, h.Storage, 25*time.Millisecond, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	called := false
	h.Storage.HTTP.Transport = completionTransport(func(r *http.Request) (*http.Response, error) {
		called = true
		deadline, ok := r.Context().Deadline()
		outer, _ := ctx.Deadline()
		if !ok || !deadline.Before(outer.Add(-time.Second)) {
			t.Error("configured item deadline was not applied")
		}
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	if err := svc.Reconcile(ctx); !called || !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		t.Fatalf("item timeout: called=%v error=%v parent=%v", called, err, ctx.Err())
	}
}

func TestConfiguredDraftCleanup(t *testing.T) {
	h, _, _ := testHub(t)
	ctx := context.Background()
	token := credential(t, h, "one")
	create(t, h, token, "stale")
	create(t, h, token, "fresh")
	if _, err := h.Store.DB.ExecContext(ctx, "UPDATE reports SET updated_at=? WHERE id='stale'", time.Now().Add(-time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	// A one-hour-old draft must expire with this policy, rather than the default 24 hours.
	svc, err := publication.New(ctx, h.Store, h.Storage, time.Second, 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"stale": model.StateDeleted, "fresh": model.StateDraft} {
		run, err := h.Store.Run(ctx, id)
		if err != nil {
			t.Fatal(id, err)
		}
		if run.State != want {
			t.Fatalf("%s: state=%s", id, run.State)
		}
	}
}
