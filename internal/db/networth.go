package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// networth.go -- daily net worth snapshots and the corporation exclusion list.

const netWorthDetailPurpose = "networth_snapshots.detail"

// NetWorthPoint is one day of the trend line.
type NetWorthPoint struct {
	Date     string  `json:"date"`
	TotalISK float64 `json:"total_isk"`
}

// NetWorthSnapshot is the latest stored computation, with its detail JSON.
type NetWorthSnapshot struct {
	Date      string
	TotalISK  float64
	Detail    string
	UpdatedAt string
}

// UpsertNetWorthSnapshot stores the day's figure; a later call the same UTC day
// replaces the earlier one.
func (d *DB) UpsertNetWorthSnapshot(userID string, at time.Time, totalISK float64, detailJSON string) error {
	if d == nil || d.sql == nil {
		return fmt.Errorf("no database")
	}
	userID = normalizeUserID(userID)
	protected, err := d.protectPrivateString(userID, netWorthDetailPurpose, detailJSON)
	if err != nil {
		return err
	}
	at = at.UTC()
	_, err = d.sql.Exec(`
		INSERT INTO networth_snapshots (user_id, snapshot_date, total_isk, detail_private, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(user_id, snapshot_date) DO UPDATE SET
			total_isk = excluded.total_isk,
			detail_private = excluded.detail_private,
			updated_at = excluded.updated_at`,
		userID, at.Format("2006-01-02"), totalISK, protected, at.Format(time.RFC3339))
	return err
}

// GetLatestNetWorthSnapshot returns the most recent snapshot, or nil.
func (d *DB) GetLatestNetWorthSnapshot(userID string) (*NetWorthSnapshot, error) {
	if d == nil || d.sql == nil {
		return nil, fmt.Errorf("no database")
	}
	userID = normalizeUserID(userID)
	var s NetWorthSnapshot
	var detail string
	err := d.sql.QueryRow(`
		SELECT snapshot_date, total_isk, detail_private, updated_at
		FROM networth_snapshots WHERE user_id = ?
		ORDER BY snapshot_date DESC LIMIT 1`, userID).Scan(&s.Date, &s.TotalISK, &detail, &s.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(detail) != "" {
		opened, err := d.openPrivateString(userID, netWorthDetailPurpose, detail)
		if err != nil {
			return nil, err
		}
		s.Detail = opened
	}
	return &s, nil
}

// ListNetWorthHistory returns daily totals from since (inclusive), oldest first.
func (d *DB) ListNetWorthHistory(userID string, since time.Time) ([]NetWorthPoint, error) {
	if d == nil || d.sql == nil {
		return nil, fmt.Errorf("no database")
	}
	userID = normalizeUserID(userID)
	rows, err := d.sql.Query(`
		SELECT snapshot_date, total_isk FROM networth_snapshots
		WHERE user_id = ? AND snapshot_date >= ?
		ORDER BY snapshot_date ASC`, userID, since.UTC().Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NetWorthPoint{}
	for rows.Next() {
		var p NetWorthPoint
		if err := rows.Scan(&p.Date, &p.TotalISK); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetNetWorthExcludedCorps returns the corporations left out of net worth.
func (d *DB) GetNetWorthExcludedCorps(userID string) ([]int64, error) {
	if d == nil || d.sql == nil {
		return nil, fmt.Errorf("no database")
	}
	userID = normalizeUserID(userID)
	var raw string
	err := d.sql.QueryRow(`SELECT excluded_corporation_ids FROM networth_settings WHERE user_id = ?`, userID).Scan(&raw)
	if err == sql.ErrNoRows {
		return []int64{}, nil
	}
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return []int64{}, nil
	}
	return ids, nil
}

// SetNetWorthExcludedCorps replaces the exclusion list.
func (d *DB) SetNetWorthExcludedCorps(userID string, ids []int64) error {
	if d == nil || d.sql == nil {
		return fmt.Errorf("no database")
	}
	userID = normalizeUserID(userID)
	seen := map[int64]bool{}
	clean := []int64{}
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			clean = append(clean, id)
		}
	}
	sort.Slice(clean, func(i, j int) bool { return clean[i] < clean[j] })
	raw, err := json.Marshal(clean)
	if err != nil {
		return err
	}
	_, err = d.sql.Exec(`
		INSERT INTO networth_settings (user_id, excluded_corporation_ids) VALUES (?, ?)
		ON CONFLICT(user_id) DO UPDATE SET excluded_corporation_ids = excluded.excluded_corporation_ids`,
		userID, string(raw))
	return err
}
