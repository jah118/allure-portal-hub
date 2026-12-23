package store

import (
	"context"
	"encoding/json"
	"time"

	"allure-portal-hub/internal/model"
)

const runCols = `sequence,id,project_slug,branch,name,state,summary,metadata,created_at,updated_at,publication_error`

func scanRun(row scanner) (model.Run, error) {
	var r model.Run
	var summary, meta string
	err := row.Scan(&r.Sequence, &r.ID, &r.ProjectSlug, &r.Branch, &r.Name, &r.State, &summary, &meta,
		&r.CreatedAt, &r.UpdatedAt, &r.PublicationError)
	if err != nil {
		return r, err
	}
	if err = json.Unmarshal([]byte(summary), &r.Summary); err != nil {
		return r, err
	}
	err = json.Unmarshal([]byte(meta), &r.Metadata)
	return r, err
}

func scanBranch(row scanner) (string, error) {
	var branch string
	err := row.Scan(&branch)
	return branch, err
}

func (s *Store) Run(ctx context.Context, id string) (model.Run, error) {
	return scanRun(s.DB.QueryRowContext(ctx, `SELECT `+runCols+` FROM reports WHERE id=?`, id))
}

// Reserve binds a report UUID to its project and branch, or returns the existing binding.
// Tombstoned IDs and IDs bound to another project or branch fail with ErrConflict.
func (s *Store) Reserve(ctx context.Context, r model.Run) (model.Run, error) {
	var retired bool
	if err := s.DB.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM report_tombstones WHERE id=?)`, r.ID).Scan(&retired); err != nil {
		return r, err
	}
	if retired {
		return r, ErrConflict
	}
	now := time.Now().Unix()
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO reports(id,project_slug,branch,name,created_at,updated_at) VALUES(?,?,?,?,?,?)
		 ON CONFLICT(id) DO NOTHING`,
		r.ID, r.ProjectSlug, r.Branch, r.Name, now, now)
	if err != nil {
		return r, err
	}
	saved, err := s.Run(ctx, r.ID)
	if err != nil {
		return r, err
	}
	if saved.ProjectSlug != r.ProjectSlug || saved.Branch != r.Branch {
		return saved, ErrConflict
	}
	return saved, nil
}

// RunsPageSize is the maximum number of reports Runs returns.
const RunsPageSize = 100

// Runs lists reports newest first. An empty branch means all branches; before 0 starts from the newest.
func (s *Store) Runs(ctx context.Context, slug, branch string, before int64) ([]model.Run, error) {
	return collect(ctx, s.DB, scanRun,
		`SELECT `+runCols+` FROM reports
		 WHERE project_slug=? AND (?='' OR branch=?) AND (?=0 OR sequence<?)
		 ORDER BY sequence DESC LIMIT ?`,
		slug, branch, branch, before, before, RunsPageSize)
}

func (s *Store) Branches(ctx context.Context, slug string) ([]string, error) {
	return collect(ctx, s.DB, scanBranch,
		`SELECT DISTINCT branch FROM reports WHERE project_slug=? ORDER BY branch`, slug)
}

func (s *Store) ActiveRuns(ctx context.Context) ([]model.Run, error) {
	return collect(ctx, s.DB, scanRun,
		`SELECT `+runCols+` FROM reports WHERE state NOT IN ('expired','deleted') ORDER BY sequence`)
}

// Latest is the newest accepted ready report, ordered by portal sequence rather than completion time.
func (s *Store) Latest(ctx context.Context, slug, branch string) (model.Run, error) {
	return scanRun(s.DB.QueryRowContext(ctx,
		`SELECT `+runCols+` FROM reports WHERE project_slug=? AND branch=? AND state='ready'
		 ORDER BY sequence DESC LIMIT 1`,
		slug, branch))
}

func (s *Store) State(ctx context.Context, id, state string) error {
	if state == model.StateDeleted {
		return s.finishReport(ctx, id, state)
	}
	return changed(s.DB.ExecContext(ctx,
		`UPDATE reports SET state=?,publication_error='',updated_at=? WHERE id=?`, state, time.Now().Unix(), id))
}

// BeginCompletion stores the completion payload once and moves the report to completing.
// A different payload for the same report fails with ErrConflict.
func (s *Store) BeginCompletion(ctx context.Context, id string, payload json.RawMessage) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // no-op after Commit
	if _, err = tx.ExecContext(ctx,
		`INSERT INTO pending_completions(report_id,payload) VALUES(?,?) ON CONFLICT(report_id) DO NOTHING`,
		id, string(payload)); err != nil {
		return err
	}
	var saved string
	if err = tx.QueryRowContext(ctx,
		`SELECT payload FROM pending_completions WHERE report_id=?`, id).Scan(&saved); err != nil {
		return err
	}
	if saved != string(payload) {
		return ErrConflict
	}
	if err = changed(tx.ExecContext(ctx,
		`UPDATE reports SET state='completing',publication_error='',updated_at=?
		 WHERE id=? AND state IN ('draft','completing')`,
		time.Now().Unix(), id)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Completion(ctx context.Context, id string) (json.RawMessage, error) {
	var payload string
	err := s.DB.QueryRowContext(ctx, `SELECT payload FROM pending_completions WHERE report_id=?`, id).Scan(&payload)
	return json.RawMessage(payload), err
}

func (s *Store) FinishCompletion(ctx context.Context, id string) error {
	return s.finishReport(ctx, id, model.StateReady)
}

func (s *Store) finishReport(ctx context.Context, id, state string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // no-op after Commit
	if err = changed(tx.ExecContext(ctx,
		`UPDATE reports SET state=?,publication_error='',updated_at=? WHERE id=?`,
		state, time.Now().Unix(), id)); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM pending_completions WHERE report_id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// Touch records upload activity, which postpones abandoned-draft cleanup.
func (s *Store) Touch(ctx context.Context, id string) error {
	return changed(s.DB.ExecContext(ctx,
		`UPDATE reports SET publication_error='',updated_at=? WHERE id=?`, time.Now().Unix(), id))
}

func (s *Store) PublicationError(ctx context.Context, id, message string) error {
	// Error retries are not upload activity and must not postpone abandoned-draft cleanup.
	return changed(s.DB.ExecContext(ctx, `UPDATE reports SET publication_error=? WHERE id=?`, message, id))
}

func (s *Store) RunName(ctx context.Context, id, name string) error {
	return changed(s.DB.ExecContext(ctx,
		`UPDATE reports SET name=?,updated_at=? WHERE id=?`, name, time.Now().Unix(), id))
}

func (s *Store) Summary(ctx context.Context, id string, v model.Summary, m model.Metadata) error {
	summary, _ := json.Marshal(v)
	meta, _ := json.Marshal(m)
	return changed(s.DB.ExecContext(ctx,
		`UPDATE reports SET summary=?,metadata=?,updated_at=? WHERE id=?`,
		string(summary), string(meta), time.Now().Unix(), id))
}

// HasDeletableRuns checks the entire branch, including reports outside the current page.
func (s *Store) HasDeletableRuns(ctx context.Context, slug, branch string) (bool, error) {
	var exists bool
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM reports WHERE project_slug=? AND branch=?
		AND state NOT IN ('deleted','expired','deleting'))`, slug, branch).Scan(&exists)
	return exists, err
}

// HasOlderRuns checks whether a history page has a successor.
func (s *Store) HasOlderRuns(ctx context.Context, slug, branch string, before int64) (bool, error) {
	var exists bool
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM reports WHERE project_slug=? AND (?='' OR branch=?) AND sequence<?)`, slug, branch, branch, before).Scan(&exists)
	return exists, err
}
