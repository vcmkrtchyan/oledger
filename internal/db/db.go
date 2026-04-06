package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"oledger/internal/models"
	"oledger/internal/stats"

	_ "github.com/mattn/go-sqlite3"
)

// ErrInvalidLedgerAfterMemberRemoval means deleting this member's transactions would leave
// a negative wallet, share, or borrowed balance when replaying the remaining ledger.
var ErrInvalidLedgerAfterMemberRemoval = errors.New("invalid ledger after removing member's history")

// ErrMemberNotFound is returned when no member matches the wallet and id.
var ErrMemberNotFound = errors.New("member not found")

// ErrTransactionNotFound is returned when no transaction matches the wallet and id.
var ErrTransactionNotFound = errors.New("transaction not found")

// ErrWalletNotFound is returned when no wallet matches the id.
var ErrWalletNotFound = errors.New("wallet not found")

func Open(path string) (*sql.DB, error) {
	d, err := sql.Open("sqlite3", path)
	if err != nil {
		return nil, err
	}
	d.SetMaxOpenConns(1)
	if _, err := d.ExecContext(context.Background(), `PRAGMA foreign_keys = ON`); err != nil {
		_ = d.Close()
		return nil, err
	}
	if err := createTables(d); err != nil {
		_ = d.Close()
		return nil, err
	}
	return d, nil
}

func createTables(d *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS wallets (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			created_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS members (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			wallet_id INTEGER NOT NULL REFERENCES wallets(id) ON DELETE CASCADE,
			name TEXT NOT NULL,
			created_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS transactions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			wallet_id INTEGER NOT NULL REFERENCES wallets(id) ON DELETE CASCADE,
			member_id INTEGER NOT NULL REFERENCES members(id) ON DELETE RESTRICT,
			type TEXT NOT NULL CHECK (type IN ('deposit','borrow','return','withdraw')),
			amount REAL NOT NULL CHECK (amount > 0),
			note TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_members_wallet ON members(wallet_id);`,
		`CREATE INDEX IF NOT EXISTS idx_tx_wallet ON transactions(wallet_id);`,
		`CREATE INDEX IF NOT EXISTS idx_tx_created ON transactions(wallet_id, created_at, id);`,
		`CREATE TABLE IF NOT EXISTS admin_user (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			username TEXT NOT NULL,
			password_hash TEXT NOT NULL,
			created_at TEXT NOT NULL
		);`,
	}
	for _, s := range stmts {
		if _, err := d.Exec(s); err != nil {
			return fmt.Errorf("schema: %w", err)
		}
	}
	return nil
}

func ListWallets(ctx context.Context, d *sql.DB) ([]models.Wallet, error) {
	rows, err := d.QueryContext(ctx, `SELECT id, name, created_at FROM wallets ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Wallet
	for rows.Next() {
		var w models.Wallet
		var ca string
		if err := rows.Scan(&w.ID, &w.Name, &ca); err != nil {
			return nil, err
		}
		w.CreatedAt, _ = time.Parse(time.RFC3339Nano, ca)
		out = append(out, w)
	}
	return out, rows.Err()
}

func CreateWallet(ctx context.Context, d *sql.DB, name string) (int64, error) {
	return insertWallet(ctx, d, name)
}

func insertWallet(ctx context.Context, ex TxExecutor, name string) (int64, error) {
	res, err := ex.ExecContext(ctx, `INSERT INTO wallets(name, created_at) VALUES(?,?)`, name, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// CreateWalletTx creates a wallet inside an existing SQL transaction.
func CreateWalletTx(ctx context.Context, tx *sql.Tx, name string) (int64, error) {
	return insertWallet(ctx, tx, name)
}

func GetWallet(ctx context.Context, d *sql.DB, id int64) (*models.Wallet, error) {
	row := d.QueryRowContext(ctx, `SELECT id, name, created_at FROM wallets WHERE id = ?`, id)
	var w models.Wallet
	var ca string
	if err := row.Scan(&w.ID, &w.Name, &ca); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	w.CreatedAt, _ = time.Parse(time.RFC3339Nano, ca)
	return &w, nil
}

func UpdateWalletName(ctx context.Context, d *sql.DB, id int64, name string) error {
	res, err := d.ExecContext(ctx, `UPDATE wallets SET name = ? WHERE id = ?`, name, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrWalletNotFound
	}
	return nil
}

func DeleteWallet(ctx context.Context, d *sql.DB, id int64) error {
	res, err := d.ExecContext(ctx, `DELETE FROM wallets WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrWalletNotFound
	}
	return nil
}

func ListMembers(ctx context.Context, d *sql.DB, walletID int64) ([]models.Member, error) {
	rows, err := d.QueryContext(ctx, `SELECT id, wallet_id, name, created_at FROM members WHERE wallet_id = ? ORDER BY name`, walletID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Member
	for rows.Next() {
		var m models.Member
		var ca string
		if err := rows.Scan(&m.ID, &m.WalletID, &m.Name, &ca); err != nil {
			return nil, err
		}
		m.CreatedAt, _ = time.Parse(time.RFC3339Nano, ca)
		out = append(out, m)
	}
	return out, rows.Err()
}

func CreateMember(ctx context.Context, d *sql.DB, walletID int64, name string) (int64, error) {
	return insertMember(ctx, d, walletID, name)
}

func insertMember(ctx context.Context, ex TxExecutor, walletID int64, name string) (int64, error) {
	res, err := ex.ExecContext(ctx, `INSERT INTO members(wallet_id, name, created_at) VALUES(?,?,?)`,
		walletID, name, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// CreateMemberTx creates a member inside an existing SQL transaction.
func CreateMemberTx(ctx context.Context, tx *sql.Tx, walletID int64, name string) (int64, error) {
	return insertMember(ctx, tx, walletID, name)
}

func GetMember(ctx context.Context, d *sql.DB, walletID, memberID int64) (*models.Member, error) {
	row := d.QueryRowContext(ctx, `SELECT id, wallet_id, name, created_at FROM members WHERE id = ? AND wallet_id = ?`, memberID, walletID)
	var m models.Member
	var ca string
	if err := row.Scan(&m.ID, &m.WalletID, &m.Name, &ca); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	m.CreatedAt, _ = time.Parse(time.RFC3339Nano, ca)
	return &m, nil
}

func UpdateMemberName(ctx context.Context, d *sql.DB, walletID, memberID int64, name string) error {
	res, err := d.ExecContext(ctx, `UPDATE members SET name = ? WHERE id = ? AND wallet_id = ?`, name, memberID, walletID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return errors.New("member not found")
	}
	return nil
}

func GetTransaction(ctx context.Context, d *sql.DB, walletID, txID int64) (*models.TransactionRow, error) {
	row := d.QueryRowContext(ctx, `SELECT t.id, t.wallet_id, t.member_id, t.type, t.amount, t.note, t.created_at, m.name
		FROM transactions t JOIN members m ON m.id = t.member_id
		WHERE t.id = ? AND t.wallet_id = ?`, txID, walletID)
	var tr models.TransactionRow
	var ca, typ string
	if err := row.Scan(&tr.ID, &tr.WalletID, &tr.MemberID, &typ, &tr.Amount, &tr.Note, &ca, &tr.MemberName); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	tr.Type = models.TxType(typ)
	tr.CreatedAt, _ = time.Parse(time.RFC3339Nano, ca)
	return &tr, nil
}

func UpdateTransaction(ctx context.Context, d *sql.DB, walletID, txID int64, amount float64, note string) error {
	res, err := d.ExecContext(ctx, `UPDATE transactions SET amount = ?, note = ? WHERE id = ? AND wallet_id = ?`,
		amount, note, txID, walletID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrTransactionNotFound
	}
	return nil
}

func ListTransactions(ctx context.Context, d *sql.DB, walletID int64) ([]models.TransactionRow, error) {
	q := `SELECT t.id, t.wallet_id, t.member_id, t.type, t.amount, t.note, t.created_at, m.name
		FROM transactions t JOIN members m ON m.id = t.member_id
		WHERE t.wallet_id = ?
		ORDER BY t.created_at ASC, t.id ASC`
	rows, err := d.QueryContext(ctx, q, walletID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.TransactionRow
	for rows.Next() {
		var tr models.TransactionRow
		var ca, typ string
		if err := rows.Scan(&tr.ID, &tr.WalletID, &tr.MemberID, &typ, &tr.Amount, &tr.Note, &ca, &tr.MemberName); err != nil {
			return nil, err
		}
		tr.Type = models.TxType(typ)
		tr.CreatedAt, _ = time.Parse(time.RFC3339Nano, ca)
		out = append(out, tr)
	}
	return out, rows.Err()
}

// TxExecutor matches *sql.DB and *sql.Tx for inserts.
type TxExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func InsertTransaction(ctx context.Context, ex TxExecutor, walletID, memberID int64, typ models.TxType, amount float64, note string) (int64, error) {
	return InsertTransactionAt(ctx, ex, walletID, memberID, typ, amount, note, time.Now().UTC())
}

// InsertTransactionAt inserts a ledger row with an explicit timestamp (e.g. import).
func InsertTransactionAt(ctx context.Context, ex TxExecutor, walletID, memberID int64, typ models.TxType, amount float64, note string, at time.Time) (int64, error) {
	res, err := ex.ExecContext(ctx,
		`INSERT INTO transactions(wallet_id, member_id, type, amount, note, created_at) VALUES(?,?,?,?,?,?)`,
		walletID, memberID, string(typ), amount, note, at.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func AddTransaction(ctx context.Context, d *sql.DB, walletID, memberID int64, typ models.TxType, amount float64, note string) (int64, error) {
	return InsertTransaction(ctx, d, walletID, memberID, typ, amount, note)
}

// DeleteTransaction removes a row by id scoped to wallet_id. Ledger totals are derived by replaying remaining rows.
func DeleteTransaction(ctx context.Context, d *sql.DB, walletID, txID int64) error {
	res, err := d.ExecContext(ctx, `DELETE FROM transactions WHERE id = ? AND wallet_id = ?`, txID, walletID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return errors.New("transaction not found")
	}
	return nil
}

// DeleteMember removes all transactions for the member, then the member row.
// Balances are implicit in the remaining ledger; the operation is rejected if replay would be invalid.
func DeleteMember(ctx context.Context, d *sql.DB, walletID, memberID int64) error {
	if m, err := GetMember(ctx, d, walletID, memberID); err != nil {
		return err
	} else if m == nil {
		return ErrMemberNotFound
	}

	txns, err := ListTransactions(ctx, d, walletID)
	if err != nil {
		return err
	}
	remaining := make([]models.TransactionRow, 0, len(txns))
	for _, t := range txns {
		if t.MemberID != memberID {
			remaining = append(remaining, t)
		}
	}
	if err := stats.ValidateReplayedLedger(remaining); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidLedgerAfterMemberRemoval, err)
	}

	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM transactions WHERE wallet_id = ? AND member_id = ?`, walletID, memberID); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM members WHERE id = ? AND wallet_id = ?`, memberID, walletID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrMemberNotFound
	}
	return tx.Commit()
}
