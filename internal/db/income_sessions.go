package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// income_sessions.go -- baselines for the ISK/h tab.
//
// A user has at most one active session: starting a new one ends the old one.
// The baseline (wallet balance and item counts) and the final summary are
// stored through the privacy codec because they reveal wallet and inventory.

const (
	incomeBaselinePurpose = "income_sessions.baseline"
	incomeSummaryPurpose  = "income_sessions.summary"
)

// IncomeSessionBaseline is the state recorded when a session starts.
type IncomeSessionBaseline struct {
	WalletISK float64         `json:"wallet_isk"`
	Items     map[int32]int64 `json:"items"`
}

// IncomeSessionSummary is the result frozen when a session ends.
type IncomeSessionSummary struct {
	ElapsedHours float64 `json:"elapsed_hours"`
	WalletDelta  float64 `json:"wallet_delta"`
	ItemsNet     float64 `json:"items_net"`
	NetISK       float64 `json:"net_isk"`
	ISKPerHour   float64 `json:"isk_per_hour"`
}

// IncomeSession is one stored session. Baseline is only loaded by
// GetActiveIncomeSession; Summary only exists once the session has ended
// with a result.
type IncomeSession struct {
	ID           int64                  `json:"id"`
	Scope        string                 `json:"scope"`
	CharacterIDs []int64                `json:"character_ids"`
	StartedAt    string                 `json:"started_at"`
	EndedAt      string                 `json:"ended_at,omitempty"`
	Baseline     *IncomeSessionBaseline `json:"-"`
	Summary      *IncomeSessionSummary  `json:"summary,omitempty"`
}

// StartIncomeSession ends any active session for the user and starts a new one.
func (d *DB) StartIncomeSession(userID, scope string, characterIDs []int64, startedAt time.Time, baseline IncomeSessionBaseline) (IncomeSession, error) {
	if d == nil || d.sql == nil {
		return IncomeSession{}, fmt.Errorf("no database")
	}
	userID = normalizeUserID(userID)
	if len(characterIDs) == 0 {
		return IncomeSession{}, fmt.Errorf("income session: no characters")
	}
	ids, err := json.Marshal(characterIDs)
	if err != nil {
		return IncomeSession{}, err
	}
	raw, err := json.Marshal(baseline)
	if err != nil {
		return IncomeSession{}, err
	}
	protected, err := d.protectPrivateString(userID, incomeBaselinePurpose, string(raw))
	if err != nil {
		return IncomeSession{}, err
	}
	started := startedAt.UTC().Format(time.RFC3339)

	tx, err := d.sql.Begin()
	if err != nil {
		return IncomeSession{}, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE income_sessions SET ended_at = ? WHERE user_id = ? AND ended_at = ''`, started, userID); err != nil {
		return IncomeSession{}, err
	}
	res, err := tx.Exec(`
		INSERT INTO income_sessions (user_id, scope, character_ids, started_at, baseline_private)
		VALUES (?, ?, ?, ?, ?)`, userID, scope, string(ids), started, protected)
	if err != nil {
		return IncomeSession{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return IncomeSession{}, err
	}
	if err := tx.Commit(); err != nil {
		return IncomeSession{}, err
	}
	b := baseline
	return IncomeSession{ID: id, Scope: scope, CharacterIDs: characterIDs, StartedAt: started, Baseline: &b}, nil
}

// GetActiveIncomeSession returns the user's running session with its baseline,
// or nil when there is none.
func (d *DB) GetActiveIncomeSession(userID string) (*IncomeSession, error) {
	if d == nil || d.sql == nil {
		return nil, fmt.Errorf("no database")
	}
	userID = normalizeUserID(userID)
	var s IncomeSession
	var ids, baseline string
	err := d.sql.QueryRow(`
		SELECT id, scope, character_ids, started_at, baseline_private
		FROM income_sessions WHERE user_id = ? AND ended_at = ''
		ORDER BY id DESC LIMIT 1`, userID).Scan(&s.ID, &s.Scope, &ids, &s.StartedAt, &baseline)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(ids), &s.CharacterIDs); err != nil {
		return nil, fmt.Errorf("income session %d: character ids: %w", s.ID, err)
	}
	opened, err := d.openPrivateString(userID, incomeBaselinePurpose, baseline)
	if err != nil {
		return nil, err
	}
	var b IncomeSessionBaseline
	if err := json.Unmarshal([]byte(opened), &b); err != nil {
		return nil, fmt.Errorf("income session %d: baseline: %w", s.ID, err)
	}
	if b.Items == nil {
		b.Items = map[int32]int64{}
	}
	s.Baseline = &b
	return &s, nil
}

// EndIncomeSession ends the user's session with the given ID and freezes its
// summary. Summary may be nil when no result could be computed.
func (d *DB) EndIncomeSession(userID string, id int64, endedAt time.Time, summary *IncomeSessionSummary) error {
	if d == nil || d.sql == nil {
		return fmt.Errorf("no database")
	}
	userID = normalizeUserID(userID)
	protected := ""
	if summary != nil {
		raw, err := json.Marshal(summary)
		if err != nil {
			return err
		}
		if protected, err = d.protectPrivateString(userID, incomeSummaryPurpose, string(raw)); err != nil {
			return err
		}
	}
	res, err := d.sql.Exec(`
		UPDATE income_sessions SET ended_at = ?, summary_private = ?
		WHERE user_id = ? AND id = ? AND ended_at = ''`,
		endedAt.UTC().Format(time.RFC3339), protected, userID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("income session %d is not running", id)
	}
	return nil
}

// ListIncomeSessions returns the user's ended sessions, newest first.
func (d *DB) ListIncomeSessions(userID string, limit int) ([]IncomeSession, error) {
	if d == nil || d.sql == nil {
		return nil, fmt.Errorf("no database")
	}
	userID = normalizeUserID(userID)
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	rows, err := d.sql.Query(`
		SELECT id, scope, character_ids, started_at, ended_at, summary_private
		FROM income_sessions WHERE user_id = ? AND ended_at != ''
		ORDER BY id DESC LIMIT ?`, userID, limit)
	if err != nil {
		return nil, err
	}
	out := []IncomeSession{}
	var summaries []string
	for rows.Next() {
		var s IncomeSession
		var ids, summary string
		if err := rows.Scan(&s.ID, &s.Scope, &ids, &s.StartedAt, &s.EndedAt, &summary); err != nil {
			rows.Close()
			return nil, err
		}
		_ = json.Unmarshal([]byte(ids), &s.CharacterIDs)
		out = append(out, s)
		summaries = append(summaries, summary)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	// Decrypt only after the rows are closed: the DB has one connection and
	// opening a private value can query (cold vault key), which would wait
	// forever on the connection the open rows still hold.
	for i, summary := range summaries {
		if strings.TrimSpace(summary) == "" {
			continue
		}
		opened, err := d.openPrivateString(userID, incomeSummaryPurpose, summary)
		if err != nil {
			return nil, err
		}
		var sum IncomeSessionSummary
		if json.Unmarshal([]byte(opened), &sum) == nil {
			out[i].Summary = &sum
		}
	}
	return out, nil
}
