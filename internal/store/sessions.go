package store

import (
	"context"
	"time"

	"allure-portal-hub/internal/model"
)

func (s *Store) AddSession(ctx context.Context, hash, user, csrf string, expiresAt time.Time) error {
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO sessions(hash,user_id,csrf,expires_at) VALUES(?,?,?,?)`,
		hash, user, csrf, expiresAt.Unix())
	return err
}

// AddAuthenticatedSession commits a login only while the credentials checked by the caller are current.
func (s *Store) AddAuthenticatedSession(ctx context.Context, hash string, user model.User, csrf, previousHash string, expiresAt time.Time) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // no-op after Commit
	// OWASP session revocation: a concurrent password reset or disable must win over an in-flight login.
	if err = changed(tx.ExecContext(ctx,
		`INSERT INTO sessions(hash,user_id,csrf,expires_at)
		 SELECT ?,id,?,? FROM users WHERE id=? AND username=? AND password_hash=? AND role=? AND enabled=1`,
		hash, csrf, expiresAt.Unix(), user.ID, user.Username, user.PasswordHash, user.Role)); err != nil {
		return err
	}
	if previousHash != "" {
		if _, err = tx.ExecContext(ctx, `DELETE FROM sessions WHERE hash=? AND hash<>?`, previousHash, hash); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Session(ctx context.Context, hash string) (model.Session, error) {
	var v model.Session
	err := s.DB.QueryRowContext(ctx,
		`SELECT u.id,u.username,u.password_hash,u.role,u.enabled,s.csrf
		 FROM sessions s JOIN users u ON u.id=s.user_id
		 WHERE s.hash=? AND s.expires_at>? AND u.enabled=1`,
		hash, time.Now().Unix(),
	).Scan(&v.User.ID, &v.User.Username, &v.User.PasswordHash, &v.User.Role, &v.User.Enabled, &v.CSRF)
	return v, err
}

func (s *Store) DeleteSession(ctx context.Context, hash string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE hash=?`, hash)
	return err
}

func (s *Store) PruneSessions(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at<=?`, time.Now().Unix())
	return err
}
