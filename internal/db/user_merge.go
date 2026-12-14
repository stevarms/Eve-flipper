package db

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Stray-user merge.
//
// Outside a hosted deployment the "user" is a browser cookie, not an EVE
// identity. Since v1.14.1 a browser that logs into a known character adopts
// that character's user_id, but whatever the browser saved under its own
// cookie before that stayed there, invisible to every browser from then on.
// MergeStrayUsers moves those rows to the one user that has logins.
//
// Two things make this more than an UPDATE of user_id:
//
//   - Private fields are sealed with the owning user's vault key, and the
//     user_id is part of the authenticated data. A relabelled row would no
//     longer decrypt, so every sealed value is opened with its old owner's
//     key and sealed again for the home user.
//   - The one-off merge script of 2026-09-23 did relabel without resealing.
//     A single repair pass reseals home rows whose values only open under
//     another user's key.

const (
	sealedValuePrefix = "evf:vault:v1:"
	// userMergeRepairMetaKey marks the repair pass as done; it scans every
	// sealed value the home user owns, which is not worth doing every start.
	userMergeRepairMetaKey = "user_merge_repair_v1"
	userMergeWarmupPurpose = "user_merge.warmup"
)

// userMergeSkipTables are never merged. auth_session is the identity map
// itself; vault_state and security_events belong to a browser's own vault,
// and a stray vault must stay so its key can open what it sealed.
var userMergeSkipTables = map[string]bool{
	"auth_session":    true,
	"vault_state":     true,
	"security_events": true,
}

// UserMergeOptions controls MergeStrayUsers.
type UserMergeOptions struct {
	// Hosted deployments have one user per person: never merge there.
	Hosted bool
	// DryRun plans the merge and reports it without writing anything.
	DryRun bool
}

// UserMergeTableReport counts what happened to one table.
type UserMergeTableReport struct {
	Moved      int `json:"moved"`
	Duplicates int `json:"duplicates"`
	Stuck      int `json:"stuck"`
	Repaired   int `json:"repaired"`
	Unreadable int `json:"unreadable"`
}

// UserMergeReport describes a merge, planned or done.
type UserMergeReport struct {
	Home    string   `json:"home"`
	Strays  []string `json:"strays"`
	Skipped string   `json:"skipped,omitempty"`
	Backup  string   `json:"backup,omitempty"`
	Applied bool     `json:"applied"`
	// Duplicates are only known when applying: they are rows the home user
	// already has, found by the UPDATE that would have collided.
	Tables map[string]*UserMergeTableReport `json:"tables"`
}

// Changes reports whether the plan would write anything.
func (r UserMergeReport) Changes() int {
	n := 0
	for _, t := range r.Tables {
		n += t.Moved + t.Repaired
	}
	return n
}

// Summary is a one-line account for the startup log.
func (r UserMergeReport) Summary() string {
	if r.Skipped != "" {
		return "skipped: " + r.Skipped
	}
	var moved, dups, stuck, repaired, unreadable int
	for _, t := range r.Tables {
		moved += t.Moved
		dups += t.Duplicates
		stuck += t.Stuck
		repaired += t.Repaired
		unreadable += t.Unreadable
	}
	return fmt.Sprintf("%d stray user(s) into %s: %d rows moved, %d duplicates dropped, %d left (unreadable seal), %d home rows resealed, %d home values unreadable",
		len(r.Strays), shortUserID(r.Home), moved, dups, stuck, repaired, unreadable)
}

func shortUserID(id string) string {
	if len(id) > 8 {
		return id[:8] + "…"
	}
	return id
}

type mergeTable struct {
	name    string
	columns []string // every column except user_id
}

// mergeChange is one planned row update, keyed by rowid.
type mergeChange struct {
	table  string
	rowid  int64
	toHome bool              // relabel user_id to home (a stray row)
	sets   map[string]string // resealed values
	rank   int               // stray precedence: lower merges first
}

// MergeStrayUsers moves rows saved under stray browser user IDs to the one
// user that has logins, resealing private fields on the way. See the file
// comment. It must run before the server takes requests.
func (d *DB) MergeStrayUsers(opts UserMergeOptions) (UserMergeReport, error) {
	report := UserMergeReport{Tables: map[string]*UserMergeTableReport{}}
	if opts.Hosted {
		report.Skipped = "hosted deployment"
		return report, nil
	}

	homes, err := d.queryStrings(`SELECT DISTINCT user_id FROM auth_session`)
	if err != nil {
		return report, fmt.Errorf("list login users: %w", err)
	}
	switch len(homes) {
	case 0:
		report.Skipped = "no logins"
		return report, nil
	case 1:
		report.Home = homes[0]
	default:
		report.Skipped = fmt.Sprintf("%d users have logins", len(homes))
		return report, nil
	}
	home := report.Home

	tables, err := d.userMergeTables()
	if err != nil {
		return report, err
	}

	// Strays, most rows first: where two strays hold the same key (one
	// setting, one singleton row), the one that was used more wins.
	strayRows := map[string]int{}
	for _, t := range tables {
		rows, err := d.sql.Query(fmt.Sprintf(`SELECT user_id, COUNT(*) FROM %q WHERE user_id <> ? GROUP BY user_id`, t.name), home)
		if err != nil {
			return report, fmt.Errorf("count %s: %w", t.name, err)
		}
		for rows.Next() {
			var uid string
			var n int
			if err := rows.Scan(&uid, &n); err != nil {
				rows.Close()
				return report, err
			}
			strayRows[uid] += n
		}
		rows.Close()
	}
	for uid := range strayRows {
		report.Strays = append(report.Strays, uid)
	}
	sort.Slice(report.Strays, func(i, j int) bool {
		a, b := report.Strays[i], report.Strays[j]
		if strayRows[a] != strayRows[b] {
			return strayRows[a] > strayRows[b]
		}
		return a < b
	})
	rank := map[string]int{}
	for i, uid := range report.Strays {
		rank[uid] = i
	}

	repair := !d.userMergeRepairDone()
	if len(report.Strays) == 0 && !repair {
		return report, nil
	}

	keys := d.warmUserMergeKeys(home, report.Strays)

	var changes []mergeChange
	for _, t := range tables {
		tr := &UserMergeTableReport{}
		planned, err := d.planUserMergeTable(t, home, rank, keys, repair, tr)
		if err != nil {
			return report, err
		}
		changes = append(changes, planned...)
		if *tr != (UserMergeTableReport{}) {
			report.Tables[t.name] = tr
		}
	}

	if opts.DryRun {
		return report, nil
	}
	if len(changes) == 0 {
		if repair {
			d.markUserMergeRepairDone()
		}
		return report, nil
	}

	backup, err := d.backupBeforeUserMerge()
	if err != nil {
		return report, fmt.Errorf("backup before merge: %w", err)
	}
	report.Backup = backup

	if err := d.applyUserMerge(home, changes, repair, report.Tables); err != nil {
		return report, err
	}
	report.Applied = true
	return report, nil
}

func (d *DB) queryStrings(query string, args ...interface{}) ([]string, error) {
	rows, err := d.sql.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// userMergeTables lists every table with a user_id column, in name order.
func (d *DB) userMergeTables() ([]mergeTable, error) {
	names, err := d.queryStrings(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list tables: %w", err)
	}
	var out []mergeTable
	for _, name := range names {
		if userMergeSkipTables[name] {
			continue
		}
		cols, err := d.queryStrings(`SELECT name FROM pragma_table_info(?)`, name)
		if err != nil {
			return nil, fmt.Errorf("columns of %s: %w", name, err)
		}
		t := mergeTable{name: name}
		hasUser := false
		for _, c := range cols {
			if c == "user_id" {
				hasUser = true
				continue
			}
			t.columns = append(t.columns, c)
		}
		if hasUser {
			out = append(out, t)
		}
	}
	return out, nil
}

// warmUserMergeKeys loads the vault key of every user whose seals the merge
// may need to open, before any transaction: a codec that has to read the
// vault table blocks forever inside one (see privateSealer). Only users in
// the returned list are ever passed to the codec. The home user comes first,
// so a home value is tried with its own key before anyone else's.
func (d *DB) warmUserMergeKeys(home string, strays []string) []string {
	if d.privacy == nil {
		return nil
	}
	candidates := []string{home}
	candidates = append(candidates, strays...)
	if vaultUsers, err := d.queryStrings(`SELECT user_id FROM vault_state ORDER BY user_id`); err == nil {
		candidates = append(candidates, vaultUsers...)
	}
	seen := map[string]bool{}
	var warm []string
	for _, uid := range candidates {
		if seen[uid] {
			continue
		}
		seen[uid] = true
		sealed, err := d.privacy.ProtectStringForStorage(uid, userMergeWarmupPurpose, "warmup")
		if err != nil || !strings.HasPrefix(sealed, sealedValuePrefix) {
			continue
		}
		warm = append(warm, uid)
	}
	return warm
}

// sealPurposes lists the purposes a value in table.column may have been
// sealed under. Config values carry their key; "_private" columns drop the
// suffix. The right one is whichever opens.
func sealPurposes(table, column string, row map[string]string) []string {
	if table == "config" && column == "value" {
		return []string{"config." + row["key"]}
	}
	out := []string{table + "." + column}
	if trimmed := strings.TrimSuffix(column, "_private"); trimmed != column {
		out = append(out, table+"."+trimmed)
	}
	return out
}

// openSealed opens value with the first warm user and purpose that works.
// Users are tried in order, so put the expected owner first.
func (d *DB) openSealed(value string, users, purposes []string) (plain, purpose, owner string, ok bool) {
	if d.privacy == nil {
		return "", "", "", false
	}
	for _, uid := range users {
		for _, p := range purposes {
			opened, err := d.privacy.OpenStringFromStorage(uid, p, value)
			if err == nil && opened != value {
				return opened, p, uid, true
			}
		}
	}
	return "", "", "", false
}

func withFirst(first string, users []string) []string {
	out := make([]string, 0, len(users)+1)
	for _, u := range users {
		if u == first {
			out = append(out, u)
		}
	}
	for _, u := range users {
		if u != first {
			out = append(out, u)
		}
	}
	return out
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// planUserMergeTable reads one table and works out every change, writing
// nothing. Rows are read in full before any codec call so no query is open
// while the codec runs.
func (d *DB) planUserMergeTable(t mergeTable, home string, rank map[string]int, keys []string, repair bool, tr *UserMergeTableReport) ([]mergeChange, error) {
	selectCols := []string{"rowid", "user_id"}
	for _, c := range t.columns {
		selectCols = append(selectCols, fmt.Sprintf("%q", c))
	}
	query := fmt.Sprintf(`SELECT %s FROM %q WHERE user_id <> ?`, strings.Join(selectCols, ", "), t.name)
	args := []interface{}{home}
	if repair {
		query = fmt.Sprintf(`SELECT %s FROM %q`, strings.Join(selectCols, ", "), t.name)
		args = nil
	}

	type rawRow struct {
		rowid  int64
		userID string
		values map[string]string // text columns only
	}
	rows, err := d.sql.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", t.name, err)
	}
	var raw []rawRow
	for rows.Next() {
		dest := make([]interface{}, len(selectCols))
		var rowid int64
		var userID string
		dest[0], dest[1] = &rowid, &userID
		vals := make([]interface{}, len(t.columns))
		for i := range t.columns {
			dest[i+2] = &vals[i]
		}
		if err := rows.Scan(dest...); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan %s: %w", t.name, err)
		}
		r := rawRow{rowid: rowid, userID: userID, values: map[string]string{}}
		for i, c := range t.columns {
			switch v := vals[i].(type) {
			case string:
				r.values[c] = v
			case []byte:
				r.values[c] = string(v)
			}
		}
		raw = append(raw, r)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", t.name, err)
	}

	var changes []mergeChange
	homeWarm := containsString(keys, home)
	for _, r := range raw {
		isHome := r.userID == home
		if isHome && !homeWarm {
			// Without the home key nothing can be checked or resealed.
			continue
		}
		sets := map[string]string{}
		ok := true
		for _, c := range t.columns {
			v, isText := r.values[c]
			if !isText || !strings.HasPrefix(v, sealedValuePrefix) {
				continue
			}
			purposes := sealPurposes(t.name, c, r.values)
			if isHome {
				if _, _, _, opens := d.openSealed(v, []string{home}, purposes); opens {
					continue
				}
			}
			plain, purpose, _, opened := d.openSealed(v, withFirst(r.userID, keys), purposes)
			if !opened || !homeWarm {
				ok = false
				break
			}
			resealed, err := d.privacy.ProtectStringForStorage(home, purpose, plain)
			if err != nil {
				ok = false
				break
			}
			sets[c] = resealed
		}
		switch {
		case isHome && !ok:
			tr.Unreadable++
		case isHome && len(sets) > 0:
			changes = append(changes, mergeChange{table: t.name, rowid: r.rowid, sets: sets, rank: -1})
			tr.Repaired++
		case isHome:
		case !ok:
			tr.Stuck++
		default:
			changes = append(changes, mergeChange{table: t.name, rowid: r.rowid, toHome: true, sets: sets, rank: rank[r.userID]})
			tr.Moved++
		}
	}
	return changes, nil
}

// backupBeforeUserMerge writes a consistent copy of the database next to it.
func (d *DB) backupBeforeUserMerge() (string, error) {
	var dbFile string
	if err := d.sql.QueryRow(`SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&dbFile); err != nil {
		return "", err
	}
	if strings.TrimSpace(dbFile) == "" {
		return "", nil // in-memory: nothing to back up
	}
	path := filepath.Join(filepath.Dir(dbFile),
		filepath.Base(dbFile)+".bak-pre-user-merge-"+time.Now().Format("20060102-150405"))
	if _, err := d.sql.Exec(`VACUUM INTO ?`, path); err != nil {
		return "", err
	}
	return path, nil
}

// applyUserMerge writes the plan in one transaction. Foreign keys are
// checked at commit, so a child row (alert_history) may move before the
// parent (watchlist) it points at.
func (d *DB) applyUserMerge(home string, changes []mergeChange, repair bool, tables map[string]*UserMergeTableReport) error {
	sort.SliceStable(changes, func(i, j int) bool { return changes[i].rank < changes[j].rank })

	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`PRAGMA defer_foreign_keys = ON`); err != nil {
		return err
	}
	for _, ch := range changes {
		cols := make([]string, 0, len(ch.sets))
		for c := range ch.sets {
			cols = append(cols, c)
		}
		sort.Strings(cols)
		var assigns []string
		var args []interface{}
		if ch.toHome {
			assigns = append(assigns, "user_id = ?")
			args = append(args, home)
		}
		for _, c := range cols {
			assigns = append(assigns, fmt.Sprintf("%q = ?", c))
			args = append(args, ch.sets[c])
		}
		args = append(args, ch.rowid)
		verb := "UPDATE"
		if ch.toHome {
			verb = "UPDATE OR IGNORE"
		}
		res, err := tx.Exec(fmt.Sprintf(`%s %q SET %s WHERE rowid = ?`, verb, ch.table, strings.Join(assigns, ", ")), args...)
		if err != nil {
			return fmt.Errorf("update %s row %d: %w", ch.table, ch.rowid, err)
		}
		if !ch.toHome {
			continue
		}
		if n, _ := res.RowsAffected(); n == 0 {
			// The home user already has this row (same key): theirs wins.
			if _, err := tx.Exec(fmt.Sprintf(`DELETE FROM %q WHERE rowid = ?`, ch.table), ch.rowid); err != nil {
				return fmt.Errorf("drop duplicate %s row %d: %w", ch.table, ch.rowid, err)
			}
			if tr := tables[ch.table]; tr != nil {
				tr.Moved--
				tr.Duplicates++
			}
		}
	}
	if repair {
		if err := markUserMergeRepairDoneWith(tx); err != nil {
			return err
		}
	}
	return tx.Commit()
}

const appMetaSchema = `CREATE TABLE IF NOT EXISTS app_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`

func (d *DB) userMergeRepairDone() bool {
	if _, err := d.sql.Exec(appMetaSchema); err != nil {
		return false
	}
	var v string
	err := d.sql.QueryRow(`SELECT value FROM app_meta WHERE key = ?`, userMergeRepairMetaKey).Scan(&v)
	return err == nil
}

func (d *DB) markUserMergeRepairDone() {
	_ = markUserMergeRepairDoneWith(d.sql)
}

type sqlExecer interface {
	Exec(query string, args ...interface{}) (sql.Result, error)
}

func markUserMergeRepairDoneWith(q sqlExecer) error {
	if _, err := q.Exec(appMetaSchema); err != nil {
		return err
	}
	_, err := q.Exec(`INSERT OR REPLACE INTO app_meta (key, value) VALUES (?, ?)`,
		userMergeRepairMetaKey, time.Now().UTC().Format(time.RFC3339))
	return err
}
