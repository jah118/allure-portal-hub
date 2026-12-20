package store

import (
	"context"
	"errors"
	"fmt"

	"allure-portal-hub/internal/auth"
	"allure-portal-hub/internal/model"
)

const userCols = `id,username,password_hash,role,enabled`

func scanUser(row scanner) (model.User, error) {
	var u model.User
	err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.Enabled)
	return u, err
}

func (s *Store) User(ctx context.Context, id string) (model.User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id=?`, id))
}

func (s *Store) UserByName(ctx context.Context, name string) (model.User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE username=?`, name))
}

func (s *Store) Users(ctx context.Context) ([]model.User, error) {
	return collect(ctx, s.DB, scanUser, `SELECT `+userCols+` FROM users ORDER BY username`)
}

// FirstAdmin returns the oldest enabled administrator, who owns projects created without an account.
func (s *Store) FirstAdmin(ctx context.Context) (model.User, error) {
	return scanUser(s.DB.QueryRowContext(ctx,
		`SELECT `+userCols+` FROM users WHERE role='admin' AND enabled=1 ORDER BY rowid LIMIT 1`))
}

// SaveUser creates or updates u. An update keeps the last enabled administrator (ErrConflict), fails
// with ErrNotFound for an unknown ID, and ends the
// user's sessions when the password, role or enabled flag changes.
func (s *Store) SaveUser(ctx context.Context, u model.User, create bool) error {
	if !model.ValidUsername(u.Username) || (u.Role != model.RoleAdmin && u.Role != model.RoleDeveloper) {
		return errors.New("invalid username or role")
	}
	if create {
		_, err := s.DB.ExecContext(ctx,
			`INSERT INTO users(id,username,password_hash,role,enabled) VALUES(?,?,?,?,?)`,
			u.ID, u.Username, u.PasswordHash, u.Role, u.Enabled)
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // no-op after Commit
	var role string
	var enabled bool
	if err = tx.QueryRowContext(ctx, `SELECT role,enabled FROM users WHERE id=?`, u.ID).Scan(&role, &enabled); err != nil {
		return err
	}
	if role == model.RoleAdmin && enabled && (u.Role != model.RoleAdmin || !u.Enabled) {
		var n int
		if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE role='admin' AND enabled=1`).Scan(&n); err != nil {
			return err
		}
		if n <= 1 {
			return fmt.Errorf("%w: the last administrator must remain enabled", ErrConflict)
		}
	}
	_, err = tx.ExecContext(ctx,
		`UPDATE users SET username=?,role=?,enabled=?,password_hash=CASE WHEN ?='' THEN password_hash ELSE ? END
		 WHERE id=?`,
		u.Username, u.Role, u.Enabled, u.PasswordHash, u.PasswordHash, u.ID)
	if err != nil {
		return err
	}
	if u.PasswordHash != "" || u.Role != role || u.Enabled != enabled {
		if _, err = tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id=?`, u.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Bootstrap creates the first administrator when the registry has no users.
func (s *Store) Bootstrap(ctx context.Context, name, password string) error {
	var n int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	// Apply the current password policy only to a new account, never to an existing installation at restart.
	hash, err := auth.Password(password)
	if err != nil {
		return err
	}
	admin := model.User{ID: model.ID(), Username: name, PasswordHash: hash, Role: model.RoleAdmin, Enabled: true}
	return s.SaveUser(ctx, admin, true)
}
