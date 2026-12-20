package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"allure-portal-hub/internal/auth"
)

// Databases created before goose tracked PRAGMA user_version: 0 (initial schema) or 2 (with
// publication_error). Both must upgrade without losing reports.
func TestPublicationMigrationPreservesExistingReports(t *testing.T) {
	for name, legacy := range map[string]string{
		"version 0": "",
		"version 2": "ALTER TABLE reports ADD COLUMN publication_error TEXT NOT NULL DEFAULT ''; PRAGMA user_version = 2;",
	} {
		t.Run(name, func(t *testing.T) { testLegacyMigration(t, legacy) })
	}
}

func TestOldPasswordHashesKeepWorkingAfterMigration(t *testing.T) {
	ctx := context.Background()
	// Independently generated with Python hashlib.pbkdf2_hmac.
	const hash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef$78e0454d296908a98a487a92cd1b7f6bb01bac7003d875df30307ff0ce51fe26"
	filename := filepath.Join(t.TempDir(), "existing.sqlite")
	db, err := sql.Open("sqlite", filename)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := migrations.ReadFile("migrations/001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(schema)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users VALUES('old','old',?,'admin',1),('new','new',?,'admin',1),('other','other','other','admin',1)`,
		"pbkdf2-sha256$"+hash, "pbkdf2-sha256$600000$"+hash); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.DB.Close() }()
	for _, name := range []string{"old", "new"} {
		u, err := s.UserByName(ctx, name)
		if err != nil || u.PasswordHash != "pbkdf2-sha256$600000$"+hash || !auth.CheckPassword(u.PasswordHash, "legacy-pass!") {
			t.Fatal(name, "cannot sign in after migration", err)
		}
	}
	u, err := s.UserByName(ctx, "other")
	if err != nil {
		t.Fatal(err)
	}
	if u.PasswordHash != "other" {
		t.Fatal("migration changed an unknown hash", u.PasswordHash)
	}
}

func testLegacyMigration(t *testing.T, legacy string) {
	ctx := context.Background()
	filename := filepath.Join(t.TempDir(), "existing.sqlite")
	db, err := sql.Open("sqlite", filename)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := migrations.ReadFile("migrations/001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(schema) + legacy); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users VALUES('owner','owner','hash','developer',1);
INSERT INTO projects VALUES('sample','Sample','','main','owner',1,0,1);
INSERT INTO reports(id,project_slug,branch,name,state,created_at,updated_at) VALUES('report-one','sample','main','Existing report','draft',10,20);`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		s, err := Open(ctx, filename)
		if err != nil {
			t.Fatal(err)
		}
		r, err := s.Run(ctx, "report-one")
		if err != nil || r.Name != "Existing report" || r.State != "draft" || r.UpdatedAt != 20 {
			t.Fatalf("migration changed report: %+v %v", r, err)
		}
		if i == 1 && r.PublicationError != "Safe diagnostic" {
			t.Fatal("diagnostic did not survive reopening")
		}
		p, err := s.Project(ctx, "sample")
		if err != nil {
			t.Fatal(err)
		}
		const branchTemplate = "https://git.example/forge/team/repo/src/branch/{branch}"
		if i == 0 && p.BranchURLTemplate != "" {
			t.Fatal("migration should leave existing projects without a custom branch template")
		}
		if i == 1 && p.BranchURLTemplate != branchTemplate {
			t.Fatal("branch template did not survive reopening")
		}
		p.BranchURLTemplate = branchTemplate
		if err := s.SaveProject(ctx, p, false); err != nil {
			t.Fatal(err)
		}
		if err := s.PublicationError(ctx, r.ID, "Safe diagnostic"); err != nil {
			t.Fatal(err)
		}
		if err := s.DB.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
