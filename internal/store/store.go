// Package store is the portal's SQLite registry: users, sessions, projects, tokens and report publication state.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"io/fs"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

var (
	ErrNotFound = sql.ErrNoRows
	ErrConflict = errors.New("conflict")
)

type Store struct{ DB *sql.DB }

func Open(ctx context.Context, filename string) (*Store, error) {
	dbPath := filepath.ToSlash(filename)
	if filepath.IsAbs(filename) && !strings.HasPrefix(dbPath, "/") {
		dbPath = "/" + dbPath
	}
	u := &url.URL{Scheme: "file", Path: dbPath}
	q := u.Query()
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "busy_timeout(10000)")
	q.Add("_pragma", "journal_mode(WAL)")
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err = migrate(ctx, db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return &Store{DB: db}, nil
}

func migrate(ctx context.Context, db *sql.DB) error {
	sqlFiles, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, db, sqlFiles,
		goose.WithGoMigrations(goose.NewGoMigration(2, &goose.GoFunc{RunTx: addPublicationError}, nil)))
	if err != nil {
		return err
	}
	// Do not Close p: it would close db, which the store keeps using.
	_, err = p.Up(ctx)
	return err
}

// addPublicationError is a Go migration because databases created before goose may already have
// the column, and SQLite has no ADD COLUMN IF NOT EXISTS.
func addPublicationError(ctx context.Context, tx *sql.Tx) error {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('reports') WHERE name='publication_error'`).Scan(&n)
	if err != nil || n > 0 {
		return err
	}
	_, err = tx.ExecContext(ctx, `ALTER TABLE reports ADD COLUMN publication_error TEXT NOT NULL DEFAULT ''`)
	return err
}

type scanner interface{ Scan(...any) error }

// collect scans every row returned by query. No rows is an empty slice, which encodes as [] rather than null.
func collect[T any](ctx context.Context, db *sql.DB, scan func(scanner) (T, error), query string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }() // rows.Err reports read errors
	// Not nil: an empty list must encode as [] in JSON.
	items := []T{}
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// changed turns an UPDATE or DELETE that touched no rows into ErrNotFound.
func changed(r sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}
