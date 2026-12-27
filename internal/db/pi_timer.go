package db

import (
	"database/sql"
	"fmt"
	"time"
)

// pi_timer.go -- the hand-reset extractor timer for characters that are not
// logged in to the app, so ESI can't report when their programs end.

// GetPIAlphaReset returns when the timer was last reset; ok is false when it
// has never been started.
func (d *DB) GetPIAlphaReset(userID string) (at time.Time, ok bool, err error) {
	if d == nil || d.sql == nil {
		return time.Time{}, false, fmt.Errorf("no database")
	}
	var raw string
	err = d.sql.QueryRow(`SELECT reset_at FROM pi_alpha_timer WHERE user_id = ?`, normalizeUserID(userID)).Scan(&raw)
	if err == sql.ErrNoRows {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	at, err = time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, false, err
	}
	return at.UTC(), true, nil
}

// SetPIAlphaReset stores the time of the last reset.
func (d *DB) SetPIAlphaReset(userID string, at time.Time) error {
	if d == nil || d.sql == nil {
		return fmt.Errorf("no database")
	}
	_, err := d.sql.Exec(`
		INSERT INTO pi_alpha_timer (user_id, reset_at) VALUES (?, ?)
		ON CONFLICT(user_id) DO UPDATE SET reset_at = excluded.reset_at`,
		normalizeUserID(userID), at.UTC().Format(time.RFC3339))
	return err
}

// ClearPIAlphaReset returns the timer to "never started".
func (d *DB) ClearPIAlphaReset(userID string) error {
	if d == nil || d.sql == nil {
		return fmt.Errorf("no database")
	}
	_, err := d.sql.Exec(`DELETE FROM pi_alpha_timer WHERE user_id = ?`, normalizeUserID(userID))
	return err
}
