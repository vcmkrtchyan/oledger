package db

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ErrAdminAlreadyInitialized is returned when creating an admin but one already exists.
var ErrAdminAlreadyInitialized = errors.New("admin user already initialized")

// AdminCredentials holds the stored admin login (single row, id = 1).
type AdminCredentials struct {
	Username     string
	PasswordHash string
}

// AdminIsInitialized reports whether the one-time setup has created the admin user.
func AdminIsInitialized(ctx context.Context, d *sql.DB) (bool, error) {
	var n int
	err := d.QueryRowContext(ctx, `SELECT COUNT(*) FROM admin_user WHERE id = 1`).Scan(&n)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// GetAdmin returns stored admin credentials, or nil if not initialized.
func GetAdmin(ctx context.Context, d *sql.DB) (*AdminCredentials, error) {
	row := d.QueryRowContext(ctx, `SELECT username, password_hash FROM admin_user WHERE id = 1`)
	var a AdminCredentials
	if err := row.Scan(&a.Username, &a.PasswordHash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &a, nil
}

// CreateInitialAdmin inserts the admin row if and only if none exists yet.
func CreateInitialAdmin(ctx context.Context, d *sql.DB, username, passwordHash string) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM admin_user WHERE id = 1`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrAdminAlreadyInitialized
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO admin_user (id, username, password_hash, created_at) VALUES (1, ?, ?, ?)`,
		username, passwordHash, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	return tx.Commit()
}
