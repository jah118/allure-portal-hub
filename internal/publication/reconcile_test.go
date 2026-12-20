package publication

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"allure-portal-hub/internal/model"
	"allure-portal-hub/internal/storage"
	"allure-portal-hub/internal/store"
)

func TestHealthyReadyReportDoesNotWaitForPublishingLock(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "portal.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.DB.Close() }()
	if err = s.SaveUser(ctx, model.User{ID: "owner", Username: "owner", PasswordHash: "x", Role: model.RoleDeveloper, Enabled: true}, true); err != nil {
		t.Fatal(err)
	}
	project := model.NewProject()
	project.Slug, project.Name, project.OwnerID = "one", "One", "owner"
	if err = s.SaveProject(ctx, project, true); err != nil {
		t.Fatal(err)
	}
	run, err := s.Reserve(ctx, model.Run{ID: "healthy", ProjectSlug: "one", Branch: "main"})
	if err != nil {
		t.Fatal(err)
	}
	run.State = model.StateReady
	if err = s.State(ctx, run.ID, run.State); err != nil {
		t.Fatal(err)
	}
	up := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer up.Close()
	svc := &Service{Store: s, Storage: storage.New(up.URL, "", "")}

	// A held lock stands in for a long upload; the repair pass must not queue behind it.
	defer svc.Exclusive()()
	done := make(chan error, 1)
	go func() { done <- svc.reconcileRun(ctx, run) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a healthy report waited for the publishing lock")
	}
}
