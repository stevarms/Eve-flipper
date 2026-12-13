package db

import (
	"fmt"
	"strings"
	"time"
)

// lp_store.go -- the user's own price per run for selling a blueprint copy.
//
// Blueprint copies only sell on contract, and the contract-based estimate is
// built from asking prices, often only a handful. When the user knows better,
// their figure replaces the estimate for that blueprint type everywhere.

// GetLPBPCPriceOverrides returns type_id -> price per run for one user.
func (d *DB) GetLPBPCPriceOverrides(userID string) (map[int32]float64, error) {
	if d == nil || d.sql == nil {
		return nil, fmt.Errorf("no database")
	}
	rows, err := d.sql.Query(`SELECT type_id, price_per_run FROM lp_bpc_price_overrides WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int32]float64{}
	for rows.Next() {
		var typeID int32
		var price float64
		if err := rows.Scan(&typeID, &price); err != nil {
			return nil, err
		}
		out[typeID] = price
	}
	return out, rows.Err()
}

// SetLPBPCPriceOverride sets or replaces one override. A price of zero or less
// is refused: clearing an override is DeleteLPBPCPriceOverride, and a zero
// stored here would read as "worthless", not "unknown".
func (d *DB) SetLPBPCPriceOverride(userID string, typeID int32, pricePerRun float64) error {
	if d == nil || d.sql == nil {
		return fmt.Errorf("no database")
	}
	if strings.TrimSpace(userID) == "" || typeID <= 0 {
		return fmt.Errorf("lp bpc price: user and type are required")
	}
	if pricePerRun <= 0 {
		return fmt.Errorf("lp bpc price: price per run must be positive")
	}
	_, err := d.sql.Exec(`
		INSERT INTO lp_bpc_price_overrides (user_id, type_id, price_per_run, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(user_id, type_id) DO UPDATE SET
			price_per_run = excluded.price_per_run,
			updated_at = excluded.updated_at`,
		userID, typeID, pricePerRun, time.Now().UTC().Format(time.RFC3339))
	return err
}

// DeleteLPBPCPriceOverride clears one override. Clearing one that is not set
// is not an error.
func (d *DB) DeleteLPBPCPriceOverride(userID string, typeID int32) error {
	if d == nil || d.sql == nil {
		return fmt.Errorf("no database")
	}
	_, err := d.sql.Exec(`DELETE FROM lp_bpc_price_overrides WHERE user_id = ? AND type_id = ?`, userID, typeID)
	return err
}

// CorpLPEntry is one player corporation's LP with one LP store corporation,
// as typed by the user. ESI cannot read corporation LP, so this is the only
// source, and it is as current as UpdatedAt.
type CorpLPEntry struct {
	HolderCorporationID int64  `json:"holder_corporation_id"`
	HolderName          string `json:"holder_name"`
	CorporationID       int32  `json:"corporation_id"`
	CorporationName     string `json:"corporation_name"`
	LoyaltyPoints       int64  `json:"loyalty_points"`
	UpdatedAt           string `json:"updated_at"`
}

// ListCorpLP returns the user's hand-entered corporation LP, largest first.
func (d *DB) ListCorpLP(userID string) ([]CorpLPEntry, error) {
	if d == nil || d.sql == nil {
		return nil, fmt.Errorf("no database")
	}
	rows, err := d.sql.Query(`
		SELECT holder_corporation_id, holder_name, corporation_id, corporation_name, loyalty_points, updated_at
		FROM lp_corp_manual WHERE user_id = ?
		ORDER BY loyalty_points DESC, holder_name, corporation_name`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CorpLPEntry{}
	for rows.Next() {
		var e CorpLPEntry
		if err := rows.Scan(&e.HolderCorporationID, &e.HolderName, &e.CorporationID, &e.CorporationName, &e.LoyaltyPoints, &e.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// SetCorpLP stores one balance. Zero or less removes the row: an empty
// corp LP wallet is the same as no entry.
func (d *DB) SetCorpLP(userID string, e CorpLPEntry) error {
	if d == nil || d.sql == nil {
		return fmt.Errorf("no database")
	}
	if strings.TrimSpace(userID) == "" || e.HolderCorporationID <= 0 || e.CorporationID <= 0 {
		return fmt.Errorf("corp lp: user, holder corporation and LP corporation are required")
	}
	if e.LoyaltyPoints <= 0 {
		_, err := d.sql.Exec(`DELETE FROM lp_corp_manual WHERE user_id = ? AND holder_corporation_id = ? AND corporation_id = ?`,
			userID, e.HolderCorporationID, e.CorporationID)
		return err
	}
	_, err := d.sql.Exec(`
		INSERT INTO lp_corp_manual (user_id, holder_corporation_id, holder_name, corporation_id, corporation_name, loyalty_points, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id, holder_corporation_id, corporation_id) DO UPDATE SET
			holder_name = excluded.holder_name,
			corporation_name = excluded.corporation_name,
			loyalty_points = excluded.loyalty_points,
			updated_at = excluded.updated_at`,
		userID, e.HolderCorporationID, e.HolderName, e.CorporationID, e.CorporationName, e.LoyaltyPoints,
		time.Now().UTC().Format(time.RFC3339))
	return err
}
