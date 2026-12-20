package store

import (
	"context"
	"time"

	"allure-portal-hub/internal/model"
)

const (
	projectCols = `p.slug,p.name,p.repository_url,p.branch_url_template,p.default_branch,p.owner_id,u.username,p.enabled,p.deleting,p.anonymous,p.created_at,
		(SELECT count(*) FROM reports r WHERE r.project_slug=p.slug AND r.state NOT IN ('expired','deleted'))`
	projectFrom = ` FROM projects p JOIN users u ON u.id=p.owner_id`
)

func scanProject(row scanner) (model.Project, error) {
	var p model.Project
	err := row.Scan(&p.Slug, &p.Name, &p.RepositoryURL, &p.BranchURLTemplate, &p.DefaultBranch, &p.OwnerID, &p.OwnerName,
		&p.Enabled, &p.Deleting, &p.Anonymous, &p.CreatedAt, &p.RunCount)
	return p, err
}

func (s *Store) Project(ctx context.Context, slug string) (model.Project, error) {
	return scanProject(s.DB.QueryRowContext(ctx, `SELECT `+projectCols+projectFrom+` WHERE p.slug=?`, slug))
}

func (s *Store) Projects(ctx context.Context) ([]model.Project, error) {
	return collect(ctx, s.DB, scanProject, `SELECT `+projectCols+projectFrom+` ORDER BY p.name,p.slug`)
}

// ProjectLinks lists public navigation labels without loading report counts or ownership details.
func (s *Store) ProjectLinks(ctx context.Context) ([]model.Project, error) {
	return collect(ctx, s.DB, func(row scanner) (model.Project, error) {
		var p model.Project
		err := row.Scan(&p.Slug, &p.Name)
		return p, err
	}, `SELECT slug,name FROM projects WHERE deleting=0 ORDER BY name,slug`)
}

func (s *Store) SaveProject(ctx context.Context, p model.Project, create bool) error {
	if err := p.Validate(); err != nil {
		return err
	}
	if create {
		_, err := s.DB.ExecContext(ctx,
			`INSERT INTO projects(slug,name,repository_url,branch_url_template,default_branch,owner_id,enabled,anonymous,created_at)
			 VALUES(?,?,?,?,?,?,?,?,?)`,
			p.Slug, p.Name, p.RepositoryURL, p.BranchURLTemplate, p.DefaultBranch, p.OwnerID, p.Enabled, p.Anonymous, time.Now().Unix())
		return err
	}
	// Only signed-in managers update settings, so an update adopts a project created without an account.
	return changed(s.DB.ExecContext(ctx,
		`UPDATE projects SET name=?,repository_url=?,branch_url_template=?,default_branch=?,owner_id=?,enabled=?,anonymous=0 WHERE slug=? AND deleting=0`,
		p.Name, p.RepositoryURL, p.BranchURLTemplate, p.DefaultBranch, p.OwnerID, p.Enabled, p.Slug))
}

// AdoptProject makes ownerID the owner of an unclaimed project and clears its mark.
func (s *Store) AdoptProject(ctx context.Context, slug, ownerID string) error {
	return changed(s.DB.ExecContext(ctx,
		`UPDATE projects SET owner_id=?,anonymous=0 WHERE slug=? AND deleting=0 AND anonymous=1`, ownerID, slug))
}

// MarkProjectDeleting hides the project and revokes its tokens; reconciliation removes its reports.
func (s *Store) MarkProjectDeleting(ctx context.Context, slug string) error {
	if _, err := s.DB.ExecContext(ctx, `UPDATE projects SET enabled=0,deleting=1 WHERE slug=?`, slug); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM tokens WHERE project_slug=?`, slug)
	return err
}

// FinishProjectDelete removes the project once every report is deleted or expired, tombstoning their IDs.
func (s *Store) FinishProjectDelete(ctx context.Context, slug string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // no-op after Commit
	if _, err = tx.ExecContext(ctx,
		`INSERT INTO report_tombstones(id) SELECT id FROM reports WHERE project_slug=? ON CONFLICT(id) DO NOTHING`,
		slug); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx,
		`DELETE FROM reports WHERE project_slug=? AND state IN ('deleted','expired')`, slug); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx,
		`DELETE FROM projects WHERE slug=? AND deleting=1 AND NOT EXISTS(SELECT 1 FROM reports WHERE project_slug=?)`,
		slug, slug); err != nil {
		return err
	}
	return tx.Commit()
}
