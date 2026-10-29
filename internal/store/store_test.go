package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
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
	db.Close()
	for i := 0; i < 2; i++ {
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
		if err := s.PublicationError(ctx, r.ID, "Safe diagnostic"); err != nil {
			t.Fatal(err)
		}
		s.DB.Close()
	}
}
