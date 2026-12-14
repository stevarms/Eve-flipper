package db

import (
	"fmt"
	"strings"
	"testing"
)

// boundCodec seals like the real vault in the way that matters here: the
// user ID is part of what a seal is bound to, so a value relabelled to
// another user without resealing no longer opens. Users in locked cannot
// seal or open (a private vault that is not unlocked).
type boundCodec struct {
	locked map[string]bool
}

func (c boundCodec) ProtectStringForStorage(userID, purpose, value string) (string, error) {
	if strings.TrimSpace(value) == "" || strings.HasPrefix(value, sealedValuePrefix) {
		return value, nil
	}
	if c.locked[userID] {
		return "", fmt.Errorf("private vault locked")
	}
	return sealedValuePrefix + userID + "|" + purpose + "|" + value, nil
}

func (c boundCodec) OpenStringFromStorage(userID, purpose, value string) (string, error) {
	if !strings.HasPrefix(value, sealedValuePrefix) {
		return value, nil
	}
	if c.locked[userID] {
		return "", fmt.Errorf("private vault locked")
	}
	want := sealedValuePrefix + userID + "|" + purpose + "|"
	if !strings.HasPrefix(value, want) {
		return "", fmt.Errorf("message authentication failed")
	}
	return strings.TrimPrefix(value, want), nil
}

func seal(userID, purpose, value string) string {
	return sealedValuePrefix + userID + "|" + purpose + "|" + value
}

func mustExec(t *testing.T, d *DB, query string, args ...interface{}) {
	t.Helper()
	if _, err := d.sql.Exec(query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func countWhere(t *testing.T, d *DB, table, where string, args ...interface{}) int {
	t.Helper()
	var n int
	if err := d.sql.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %q WHERE %s`, table, where), args...).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func stringWhere(t *testing.T, d *DB, query string, args ...interface{}) string {
	t.Helper()
	var s string
	if err := d.sql.QueryRow(query, args...).Scan(&s); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return s
}

// mergeFixture: one home user with a login, two strays without one.
func mergeFixture(t *testing.T, codec boundCodec) *DB {
	t.Helper()
	d := openTestDB(t)
	d.SetPrivacyCodec(codec)
	mustExec(t, d, `INSERT INTO auth_session (user_id, character_id, character_name, access_token, refresh_token, expires_at) VALUES ('home', 1, 'Pilot', 'a', 'r', 0)`)
	for _, uid := range []string{"home", "stray-big", "stray-small"} {
		mustExec(t, d, `INSERT INTO vault_state (user_id, mode, status, schema_version, checkpoint_version, kdf_alg, kdf_salt, wrapped_key, key_check, plaintext_purged_at, created_at, updated_at) VALUES (?, 'standard', 'configured', 1, 2, '', '', 'w', 'k', '', '', '')`, uid)
	}
	return d
}

func TestMergeStrayUsersMovesAndReseals(t *testing.T) {
	d := mergeFixture(t, boundCodec{})
	defer d.Close()

	// Plain rows: a rule only the stray has, and one both have (home wins).
	mustExec(t, d, `INSERT INTO holding_rules (user_id, type_id) VALUES ('stray-big', 34), ('stray-big', 35), ('home', 35)`)
	// Sealed config: purpose carries the key.
	mustExec(t, d, `INSERT INTO config (user_id, key, value) VALUES ('stray-big', 'alert_discord_webhook', ?)`,
		seal("stray-big", "config.alert_discord_webhook", "https://hook"))
	// Sealed "_private" column: purpose drops the suffix.
	mustExec(t, d, `INSERT INTO wallet_archive_sync (user_id, character_id, updated_at, wallet_balance_private) VALUES ('stray-small', 7, 'now', ?)`,
		seal("stray-small", "wallet_archive_sync.wallet_balance", "123.5"))
	// The same setting in both strays: the stray with more rows wins.
	mustExec(t, d, `INSERT INTO config (user_id, key, value) VALUES ('stray-big', 'theme', 'dark'), ('stray-small', 'theme', 'light')`)

	report, err := d.MergeStrayUsers(UserMergeOptions{})
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if !report.Applied || report.Home != "home" || len(report.Strays) != 2 || report.Strays[0] != "stray-big" {
		t.Fatalf("report = %+v", report)
	}

	if n := countWhere(t, d, "holding_rules", "user_id = 'home'"); n != 2 {
		t.Fatalf("home holding rules = %d, want 2 (one moved, one already there)", n)
	}
	if n := countWhere(t, d, "holding_rules", "user_id <> 'home'"); n != 0 {
		t.Fatalf("stray holding rules left = %d, want 0 (duplicate dropped)", n)
	}
	if hr := report.Tables["holding_rules"]; hr == nil || hr.Moved != 1 || hr.Duplicates != 1 {
		t.Fatalf("holding_rules report = %+v", hr)
	}

	d.privacy = boundCodec{}
	webhook := stringWhere(t, d, `SELECT value FROM config WHERE user_id = 'home' AND key = 'alert_discord_webhook'`)
	if webhook != seal("home", "config.alert_discord_webhook", "https://hook") {
		t.Fatalf("webhook not resealed for home: %q", webhook)
	}
	balance := stringWhere(t, d, `SELECT wallet_balance_private FROM wallet_archive_sync WHERE user_id = 'home'`)
	if balance != seal("home", "wallet_archive_sync.wallet_balance", "123.5") {
		t.Fatalf("balance not resealed for home: %q", balance)
	}
	if theme := stringWhere(t, d, `SELECT value FROM config WHERE user_id = 'home' AND key = 'theme'`); theme != "dark" {
		t.Fatalf("theme = %q, want the bigger stray's 'dark'", theme)
	}
	if n := countWhere(t, d, "config", "user_id <> 'home'"); n != 0 {
		t.Fatalf("stray config rows left = %d", n)
	}
	// Vaults are never merged: a stray's key must stay to open its seals.
	if n := countWhere(t, d, "vault_state", "user_id <> 'home'"); n != 2 {
		t.Fatalf("stray vaults = %d, want 2 kept", n)
	}

	// A second run has nothing left to do.
	again, err := d.MergeStrayUsers(UserMergeOptions{})
	if err != nil || again.Applied || len(again.Strays) != 0 {
		t.Fatalf("second run = %+v, %v", again, err)
	}
}

func TestMergeStrayUsersRepairsHomeRowsMovedWithoutResealing(t *testing.T) {
	d := mergeFixture(t, boundCodec{})
	defer d.Close()
	// What the 2026-09-23 script left: relabelled to home, sealed for a stray.
	mustExec(t, d, `INSERT INTO config (user_id, key, value) VALUES ('home', 'alert_telegram_token', ?)`,
		seal("stray-small", "config.alert_telegram_token", "tg-secret"))
	// Already fine, must be left alone.
	good := seal("home", "config.alert_telegram_chat_id", "42")
	mustExec(t, d, `INSERT INTO config (user_id, key, value) VALUES ('home', 'alert_telegram_chat_id', ?)`, good)
	// Sealed for nobody we have a key for.
	lost := seal("gone", "config.alert_discord_webhook", "x")
	mustExec(t, d, `INSERT INTO config (user_id, key, value) VALUES ('home', 'alert_discord_webhook', ?)`, lost)

	report, err := d.MergeStrayUsers(UserMergeOptions{})
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	cfg := report.Tables["config"]
	if cfg == nil || cfg.Repaired != 1 || cfg.Unreadable != 1 {
		t.Fatalf("config report = %+v", cfg)
	}
	if got := stringWhere(t, d, `SELECT value FROM config WHERE user_id = 'home' AND key = 'alert_telegram_token'`); got != seal("home", "config.alert_telegram_token", "tg-secret") {
		t.Fatalf("token not repaired: %q", got)
	}
	if got := stringWhere(t, d, `SELECT value FROM config WHERE user_id = 'home' AND key = 'alert_telegram_chat_id'`); got != good {
		t.Fatalf("good value changed: %q", got)
	}
	if got := stringWhere(t, d, `SELECT value FROM config WHERE user_id = 'home' AND key = 'alert_discord_webhook'`); got != lost {
		t.Fatalf("unreadable value changed: %q", got)
	}
	// The repair pass runs once.
	if !d.userMergeRepairDone() {
		t.Fatal("repair marker not set")
	}
}

func TestMergeStrayUsersLeavesRowsItCannotReseal(t *testing.T) {
	d := mergeFixture(t, boundCodec{locked: map[string]bool{"stray-small": true}})
	defer d.Close()
	mustExec(t, d, `INSERT INTO config (user_id, key, value) VALUES ('stray-small', 'alert_discord_webhook', ?)`,
		seal("stray-small", "config.alert_discord_webhook", "https://hook"))
	mustExec(t, d, `INSERT INTO config (user_id, key, value) VALUES ('stray-small', 'theme', 'light')`)

	report, err := d.MergeStrayUsers(UserMergeOptions{})
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	cfg := report.Tables["config"]
	if cfg == nil || cfg.Moved != 1 || cfg.Stuck != 1 {
		t.Fatalf("config report = %+v", cfg)
	}
	if n := countWhere(t, d, "config", "user_id = 'stray-small' AND key = 'alert_discord_webhook'"); n != 1 {
		t.Fatal("sealed row it could not open was moved or deleted")
	}
	if n := countWhere(t, d, "config", "user_id = 'home' AND key = 'theme'"); n != 1 {
		t.Fatal("plain row was not moved")
	}
}

func TestMergeStrayUsersMovesChildBeforeParent(t *testing.T) {
	d := mergeFixture(t, boundCodec{})
	defer d.Close()
	mustExec(t, d, `PRAGMA foreign_keys = ON`)
	mustExec(t, d, `INSERT INTO watchlist (user_id, type_id, type_name, added_at) VALUES ('stray-big', 34, 'Tritanium', 'now')`)
	mustExec(t, d, `INSERT INTO alert_history (user_id, watchlist_type_id, type_name, alert_metric, alert_threshold, current_value, message, channels_sent, sent_at) VALUES ('stray-big', 34, 'Tritanium', 'm', 1, 2, 'msg', '', 'now')`)

	if _, err := d.MergeStrayUsers(UserMergeOptions{}); err != nil {
		t.Fatalf("merge: %v", err)
	}
	if n := countWhere(t, d, "alert_history", "user_id = 'home'"); n != 1 {
		t.Fatalf("alert_history under home = %d, want 1", n)
	}
	if n := countWhere(t, d, "watchlist", "user_id = 'home'"); n != 1 {
		t.Fatalf("watchlist under home = %d, want 1", n)
	}
}

func TestMergeStrayUsersSkipsHostedAndAmbiguousHomes(t *testing.T) {
	d := mergeFixture(t, boundCodec{})
	defer d.Close()
	mustExec(t, d, `INSERT INTO holding_rules (user_id, type_id) VALUES ('stray-big', 34)`)

	report, err := d.MergeStrayUsers(UserMergeOptions{Hosted: true})
	if err != nil || report.Skipped == "" || report.Applied {
		t.Fatalf("hosted run = %+v, %v", report, err)
	}

	mustExec(t, d, `INSERT INTO auth_session (user_id, character_id, character_name, access_token, refresh_token, expires_at) VALUES ('other-person', 2, 'Other', 'a', 'r', 0)`)
	report, err = d.MergeStrayUsers(UserMergeOptions{})
	if err != nil || report.Skipped == "" || report.Applied {
		t.Fatalf("two-home run = %+v, %v", report, err)
	}
	if n := countWhere(t, d, "holding_rules", "user_id = 'stray-big'"); n != 1 {
		t.Fatal("a skipped merge changed data")
	}
}

func TestMergeStrayUsersDryRunWritesNothing(t *testing.T) {
	d := mergeFixture(t, boundCodec{})
	defer d.Close()
	mustExec(t, d, `INSERT INTO holding_rules (user_id, type_id) VALUES ('stray-big', 34)`)

	report, err := d.MergeStrayUsers(UserMergeOptions{DryRun: true})
	if err != nil || report.Applied || report.Changes() != 1 {
		t.Fatalf("dry run = %+v, %v", report, err)
	}
	if n := countWhere(t, d, "holding_rules", "user_id = 'stray-big'"); n != 1 {
		t.Fatal("dry run moved a row")
	}
	if d.userMergeRepairDone() {
		t.Fatal("dry run set the repair marker")
	}
}
