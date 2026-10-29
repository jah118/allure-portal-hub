package store

import (
	"context"
	"time"

	"allure-portal-hub/internal/model"
)

func scanToken(row scanner) (model.Token, error) {
	var t model.Token
	err := row.Scan(&t.ID, &t.Name, &t.CreatedAt, &t.LastUsedAt)
	return t, err
}

func (s *Store) AddToken(ctx context.Context, slug, name, hash string) (model.Token, error) {
	t := model.Token{ID: model.ID(), Name: name, CreatedAt: time.Now().Unix()}
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO tokens(id,project_slug,name,hash,created_at) VALUES(?,?,?,?,?)`,
		t.ID, slug, t.Name, hash, t.CreatedAt)
	return t, err
}

// TokenProject returns the enabled project a token hash publishes to and records that the token was used.
func (s *Store) TokenProject(ctx context.Context, hash string) (model.Project, error) {
	p, err := scanProject(s.DB.QueryRowContext(ctx,
		`SELECT `+projectCols+projectFrom+` JOIN tokens t ON t.project_slug=p.slug
		 WHERE t.hash=? AND p.enabled=1 AND p.deleting=0`, hash))
	if err != nil {
		return p, err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE tokens SET last_used_at=? WHERE hash=?`, time.Now().Unix(), hash)
	return p, err
}

func (s *Store) Tokens(ctx context.Context, slug string) ([]model.Token, error) {
	return collect(ctx, s.DB, scanToken,
		`SELECT id,name,created_at,last_used_at FROM tokens WHERE project_slug=? ORDER BY created_at DESC`, slug)
}

func (s *Store) RevokeToken(ctx context.Context, slug, id string) error {
	return changed(s.DB.ExecContext(ctx, `DELETE FROM tokens WHERE project_slug=? AND id=?`, slug, id))
}

func (s *Store) RotateToken(ctx context.Context, slug, id, hash string) (model.Token, error) {
	return scanToken(s.DB.QueryRowContext(ctx,
		`UPDATE tokens SET hash=?,created_at=?,last_used_at=0 WHERE project_slug=? AND id=?
		 RETURNING id,name,created_at,last_used_at`,
		hash, time.Now().Unix(), slug, id))
}
