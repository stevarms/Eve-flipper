package db

import (
	"strings"
	"time"
)

// WalletSyncError is the last failed sync of one kind ("wallet" or
// "industry") for one wallet. The row is removed when that kind next succeeds.
type WalletSyncError struct {
	WalletKey   string
	Kind        string
	Error       string
	AttemptedAt string
}

// RecordWalletSyncResult stores a sync failure, or clears the stored one when
// syncErr is nil.
func (d *DB) RecordWalletSyncResult(userID, walletKey, kind string, syncErr error) error {
	userID = strings.TrimSpace(userID)
	if syncErr == nil {
		_, err := d.sql.Exec(
			`DELETE FROM wallet_sync_errors WHERE user_id = ? AND wallet_key = ? AND kind = ?`,
			userID, walletKey, kind)
		return err
	}
	_, err := d.sql.Exec(`
		INSERT INTO wallet_sync_errors (user_id, wallet_key, kind, error, attempted_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(user_id, wallet_key, kind) DO UPDATE SET
			error = excluded.error,
			attempted_at = excluded.attempted_at
	`, userID, walletKey, kind, syncErr.Error(), time.Now().UTC().Format(time.RFC3339))
	return err
}

// WalletSyncErrorsForUser returns stored failures keyed by "walletKey|kind".
func (d *DB) WalletSyncErrorsForUser(userID string) (map[string]WalletSyncError, error) {
	rows, err := d.sql.Query(
		`SELECT wallet_key, kind, error, attempted_at FROM wallet_sync_errors WHERE user_id = ?`,
		strings.TrimSpace(userID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]WalletSyncError{}
	for rows.Next() {
		var e WalletSyncError
		if err := rows.Scan(&e.WalletKey, &e.Kind, &e.Error, &e.AttemptedAt); err != nil {
			return nil, err
		}
		out[e.WalletKey+"|"+e.Kind] = e
	}
	return out, rows.Err()
}
