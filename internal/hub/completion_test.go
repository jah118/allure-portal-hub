package hub

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"

	"allure-portal-hub/internal/storage"
	"allure-portal-hub/internal/store"
)

func TestDraftEntrypointDoesNotProveCompletion(t *testing.T) {
	h, f, _ := testHub(t)
	ctx := context.Background()
	token := credential(t, h, "one")
	create(t, h, token, "pending")
	if w := request(h.Reports(), "PUT", "/api/reports/pending/files?path=index.html", token, []byte("<!doctype html>")); w.Code != 200 {
		t.Fatal(w.Body)
	}
	f.failComplete = true
	payload := []byte(`{"historyPoint":{"uuid":"pending","name":"Build 42","known":{}}}`)
	if w := request(h.Reports(), "POST", "/api/reports/pending/complete", token, payload); w.Code != 502 {
		t.Fatal("expected failed native completion", w.Code, w.Body)
	}
	if visible, err := h.Storage.Probe(ctx, "pending"); err != nil || !visible {
		t.Fatal("upstream must expose the draft index for this regression", visible, err)
	}
	if err := h.Reconcile(ctx); err == nil {
		t.Fatal("completion failure was ignored")
	}
	r, _ := h.Store.Run(ctx, "pending")
	if r.State != "completing" || f.completed["pending"] {
		t.Fatal("draft was falsely published", r.State)
	}
	if w := request(h.Reports(), "POST", "/api/report/pending/delete", token, []byte(`{}`)); w.Code != 403 {
		t.Fatal("uncertain completion may not be rolled back by a CI token", w.Code)
	}
	if w := request(h.Reports(), "POST", "/api/reports/pending/complete", token, []byte(`{"historyPoint":{"uuid":"different"}}`)); w.Code != 409 {
		t.Fatal("pending completion payload was replaced", w.Code)
	}
	f.failComplete = false
	restarted, err := New(ctx, h.Config, h.Store, storage.New(h.Config.StorageURL, h.Config.StorageBootstrapToken, h.Config.ReportBaseURL))
	if err != nil {
		t.Fatal(err)
	}
	if err = restarted.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	r, _ = h.Store.Run(ctx, "pending")
	if r.State != "ready" || !f.completed["pending"] {
		t.Fatal("durable completion was not replayed", r.State)
	}
	if f.completionAuth["pending"] != "Bearer "+restarted.Storage.ManagementToken {
		t.Fatal("restart recovery did not use the management credential")
	}
	if _, err = h.Store.Completion(ctx, "pending"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("completed history payload was retained", err)
	}
}

type completionTransport func(*http.Request) (*http.Response, error)

func (f completionTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCompletionResponseLostAfterNativeCommit(t *testing.T) {
	h, f, _ := testHub(t)
	ctx := context.Background()
	token := credential(t, h, "one")
	create(t, h, token, "lost-response")
	original := http.DefaultTransport
	h.Storage.HTTP.Transport = completionTransport(func(r *http.Request) (*http.Response, error) {
		res, err := original.RoundTrip(r)
		if err == nil && r.URL.Path == "/api/reports/lost-response/complete" {
			_, _ = io.Copy(io.Discard, res.Body)
			_ = res.Body.Close()
			return nil, errors.New("response lost after commit")
		}
		return res, err
	})
	if w := request(h.Reports(), "POST", "/api/reports/lost-response/complete", token, []byte(`{"historyPoint":{"uuid":"lost-response"}}`)); w.Code != 502 {
		t.Fatal("expected lost response", w.Code)
	}
	if !f.completed["lost-response"] {
		t.Fatal("native commit did not happen")
	}
	h.Storage.HTTP.Transport = original
	if err := h.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	r, _ := h.Store.Run(ctx, "lost-response")
	if r.State != "ready" || f.completionCalls["lost-response"] != 2 {
		t.Fatal("native immutable conflict did not confirm recovery", r.State, f.completionCalls)
	}
	if w := request(h.Reports(), "POST", "/api/reports/lost-response/complete", token, []byte(`{"historyPoint":{"uuid":"lost-response"}}`)); w.Code != 200 {
		t.Fatal("completion retry failed", w.Code)
	}
	if f.completionCalls["lost-response"] != 2 {
		t.Fatal("completed retry repeated the native write")
	}
}

func TestProjectDeletionDiscardsPendingCompletion(t *testing.T) {
	h, f, _ := testHub(t)
	ctx := context.Background()
	token := credential(t, h, "one")
	create(t, h, token, "deleted-pending")
	f.failComplete = true
	if w := request(h.Reports(), "POST", "/api/reports/deleted-pending/complete", token, []byte(`{"historyPoint":{}}`)); w.Code != 502 {
		t.Fatal(w.Code)
	}
	if err := h.Store.MarkProjectDeleting(ctx, "one"); err != nil {
		t.Fatal(err)
	}
	if err := h.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Store.Completion(ctx, "deleted-pending"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("deleted project retained pending payload", err)
	}
	if _, err := h.Store.Project(ctx, "one"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("project deletion did not finish", err)
	}
}
