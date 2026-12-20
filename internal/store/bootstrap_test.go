package store

import (
	"context"
	"path/filepath"
	"testing"

	"allure-portal-hub/internal/auth"
)

func TestBootstrapPasswordPolicyOnlyAppliesToNewAccounts(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "portal.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.DB.Close() }()
	for _, password := range []string{"", "old-password", "界界界界"} {
		if err = s.Bootstrap(ctx, "admin", password); err == nil {
			t.Fatal("bootstrap accepted a password below the new minimum")
		}
	}
	if err = s.Bootstrap(ctx, "admin", "a long bootstrap passphrase"); err != nil {
		t.Fatal(err)
	}
	first, err := s.UserByName(ctx, "admin")
	if err != nil || !auth.CheckPassword(first.PasswordHash, "a long bootstrap passphrase") {
		t.Fatal("bootstrap did not hash the password", err)
	}
	for _, password := range []string{"", "old-password", "a different long passphrase"} {
		if err = s.Bootstrap(ctx, "admin", password); err != nil {
			t.Fatal("existing registry rejected bootstrap configuration", err)
		}
	}
	after, err := s.UserByName(ctx, "admin")
	if err != nil || first != after {
		t.Fatal("restart changed the existing administrator", err)
	}
}
