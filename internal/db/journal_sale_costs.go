package db

import (
	"fmt"
	"strings"
	"time"
)

// SaleCostsForUser returns the buy prices the user typed in for past sales,
// as unit cost by sell transaction id.
func (d *DB) SaleCostsForUser(userID string) (map[int64]float64, error) {
	rows, err := d.sql.Query(
		`SELECT sell_txn_id, unit_cost FROM journal_sale_costs WHERE user_id = ?`,
		strings.TrimSpace(userID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]float64{}
	for rows.Next() {
		var id int64
		var cost float64
		if err := rows.Scan(&id, &cost); err != nil {
			return nil, err
		}
		out[id] = cost
	}
	return out, rows.Err()
}

// SetSaleCostsForUser stores one unit cost for each of the given sales, or
// removes what was stored when unitCost is nil.
func (d *DB) SetSaleCostsForUser(userID string, typeID int32, sellTxnIDs []int64, unitCost *float64) error {
	userID = strings.TrimSpace(userID)
	if userID == "" || typeID <= 0 || len(sellTxnIDs) == 0 {
		return fmt.Errorf("invalid sale cost scope")
	}
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UTC().Format(time.RFC3339)
	for _, id := range sellTxnIDs {
		if unitCost == nil {
			_, err = tx.Exec(`DELETE FROM journal_sale_costs WHERE user_id = ? AND sell_txn_id = ?`, userID, id)
		} else {
			_, err = tx.Exec(`
				INSERT INTO journal_sale_costs (user_id, sell_txn_id, type_id, unit_cost, updated_at)
				VALUES (?, ?, ?, ?, ?)
				ON CONFLICT(user_id, sell_txn_id) DO UPDATE SET
					type_id = excluded.type_id,
					unit_cost = excluded.unit_cost,
					updated_at = excluded.updated_at
			`, userID, id, typeID, *unitCost, now)
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
