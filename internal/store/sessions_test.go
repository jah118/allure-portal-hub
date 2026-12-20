package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"allure-portal-hub/internal/model"
)

func TestLoginRejectsStaleCredentials(t *testing.T) {
	for _, change := range []string{"password", "disable", "role", "username"} {
		t.Run(change, func(t *testing.T) {
			ctx := context.Background()
			s, err := Open(ctx, filepath.Join(t.TempDir(), "portal.sqlite"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = s.DB.Close() }()
			checked := model.User{ID: model.ID(), Username: "person", PasswordHash: "checked-password-hash", Role: model.RoleDeveloper, Enabled: true}
			if err = s.SaveUser(ctx, checked, true); err != nil {
				t.Fatal(err)
			}
			updated := checked
			switch change {
			case "password":
				updated.PasswordHash = "new-password-hash"
			case "disable":
				updated.Enabled = false
			case "role":
				updated.Role = model.RoleAdmin
			case "username":
				updated.Username = "renamed"
			}
			if err = s.SaveUser(ctx, updated, false); err != nil {
				t.Fatal(err)
			}
			if err = s.AddAuthenticatedSession(ctx, "stale", checked, "csrf", "", time.Now().Add(time.Hour)); !errors.Is(err, ErrNotFound) {
				t.Fatalf("login with stale %s: %v", change, err)
			}
			if _, err = s.Session(ctx, "stale"); !errors.Is(err, ErrNotFound) {
				t.Fatalf("stale credentials created a session: %v", err)
			}
		})
	}
}

func TestLoginRotatesPresentedSessionAndExpires(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "portal.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.DB.Close() }()
	u := model.User{ID: model.ID(), Username: "person", PasswordHash: "password-hash", Role: model.RoleDeveloper, Enabled: true}
	if err = s.SaveUser(ctx, u, true); err != nil {
		t.Fatal(err)
	}
	for _, hash := range []string{"old", "other-device"} {
		if err = s.AddSession(ctx, hash, u.ID, "old-csrf", time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.AddAuthenticatedSession(ctx, "new", u, "new-csrf", "old", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Session(ctx, "old"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("presented session survived sign-in: %v", err)
	}
	for _, hash := range []string{"new", "other-device"} {
		if _, err = s.Session(ctx, hash); err != nil {
			t.Fatalf("valid session %s: %v", hash, err)
		}
	}
	if _, err = s.DB.ExecContext(ctx, `UPDATE sessions SET expires_at=? WHERE hash='new'`, time.Now().Add(-time.Second).Unix()); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Session(ctx, "new"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired session accepted: %v", err)
	}
}
