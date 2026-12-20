package portal

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"allure-portal-hub/internal/auth"
	"allure-portal-hub/internal/config"
	"allure-portal-hub/internal/model"
	"allure-portal-hub/internal/publication"
	"allure-portal-hub/internal/store"
)

// readSignalBody marks the point after middleware loads the session and reads a form,
// before the management handler can acquire the publication lock.
type readSignalBody struct {
	io.Reader
	done chan struct{}
	once sync.Once
}

func (b *readSignalBody) Read(data []byte) (int, error) {
	n, err := b.Reader.Read(data)
	if err == io.EOF {
		b.once.Do(func() { close(b.done) })
	}
	return n, err
}

func (b *readSignalBody) Close() error { return nil }

func TestQueuedManagementRevalidatesSession(t *testing.T) {
	for _, change := range []string{"unchanged", "logout", "disable", "demote", "reset password", "replace CSRF"} {
		t.Run(change, func(t *testing.T) {
			ctx := context.Background()
			s, err := store.Open(ctx, filepath.Join(t.TempDir(), "portal.sqlite"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = s.DB.Close() }()
			user := model.User{ID: model.ID(), Username: "admin", PasswordHash: "existing hash", Role: model.RoleAdmin, Enabled: true}
			other := model.User{ID: model.ID(), Username: "other", PasswordHash: "existing hash", Role: model.RoleAdmin, Enabled: true}
			for _, u := range []model.User{user, other} {
				if err := s.SaveUser(ctx, u, true); err != nil {
					t.Fatal(err)
				}
			}
			hash := auth.Hash("browser")
			if err := s.AddSession(ctx, hash, user.ID, "before", time.Now().Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			svc := &publication.Service{Store: s}
			p := &Portal{config: &config.Config{BaseURL: "http://portal.example"}, store: s, publication: svc}
			handler := p.middleware(p.manage(func(w http.ResponseWriter, r *http.Request, current model.User) {
				if !current.IsAdmin() || !session(r).User.IsAdmin() {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			release := sync.OnceFunc(svc.Exclusive())
			defer release()
			body := &readSignalBody{Reader: strings.NewReader("csrf=before"), done: make(chan struct{})}
			r := httptest.NewRequest(http.MethodPost, p.config.BaseURL+"/admin/users", body)
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("Origin", p.config.BaseURL)
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "browser"})
			w := httptest.NewRecorder()
			done := make(chan struct{})
			go func() {
				handler.ServeHTTP(w, r)
				close(done)
			}()
			select {
			case <-body.done:
			case <-time.After(5 * time.Second):
				t.Fatal("request did not reach form parsing")
			}
			switch change {
			case "logout", "replace CSRF":
				err = s.DeleteSession(ctx, hash)
				if err == nil && change == "replace CSRF" {
					err = s.AddSession(ctx, hash, user.ID, "after", time.Now().Add(time.Hour))
				}
			case "disable", "demote", "reset password":
				user.PasswordHash = ""
				if change == "disable" {
					user.Enabled = false
				} else if change == "demote" {
					user.Role = model.RoleDeveloper
				} else {
					user.PasswordHash = "replacement hash"
				}
				err = s.SaveUser(ctx, user, false)
			}
			release()
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("management request did not finish")
			}
			want := http.StatusUnauthorized
			if change == "unchanged" {
				want = http.StatusNoContent
			}
			if w.Code != want {
				t.Fatalf("queued request returned %d, want %d: %s", w.Code, want, w.Body)
			}
		})
	}
}
