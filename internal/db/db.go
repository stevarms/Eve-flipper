package db

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"eve-flipper/internal/logger"

	_ "modernc.org/sqlite"
)

// DB wraps a SQLite database connection.
type DB struct {
	sql           *sql.DB
	achievementMu sync.Mutex
	privacy       PrivacyCodec
}

func dbPath() string {
	// Prefer working directory so the DB is stable across go run / go build.
	// Fall back to executable directory for deployed builds.
	if wd, err := os.Getwd(); err == nil {
		return filepath.Join(wd, "flipper.db")
	}
	exe, _ := os.Executable()
	return filepath.Join(filepath.Dir(exe), "flipper.db")
}

// Open opens (or creates) the SQLite database and runs migrations.
func Open() (*DB, error) {
	path := dbPath()
	sqlDB, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := sqlDB.Ping(); err != nil {
		return nil, fmt.Errorf("ping db: %w", err)
	}
	d := &DB{sql: sqlDB}
	if err := d.migrate(); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("migrate db: %w", err)
	}
	logger.Success("DB", fmt.Sprintf("Opened %s", path))
	return d, nil
}

// Close closes the database connection.
func (d *DB) Close() error {
	return d.sql.Close()
}

// migrationExec runs one migration statement batch in a transaction. A
// multi-statement Exec otherwise commits statement by statement, so a crash
// or error halfway through a table rebuild leaves it half done. The schema
// version stamp rides in the same batch, so it commits with the change it
// records or not at all.
func (d *DB) migrationExec(query string, args ...any) (sql.Result, error) {
	tx, err := d.sql.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(query, args...)
	if err != nil {
		return nil, err
	}
	return res, tx.Commit()
}

func (d *DB) migrate() error {
	version := 0
	// A missing table means a new database (version 0). Any other error is
	// returned: treating a transient read failure as version 0 would re-run
	// every migration, including the ones that rebuild tables.
	if err := d.sql.QueryRow("SELECT version FROM schema_version ORDER BY version DESC LIMIT 1").Scan(&version); err != nil &&
		!errors.Is(err, sql.ErrNoRows) && !strings.Contains(err.Error(), "no such table") {
		return fmt.Errorf("read schema version: %w", err)
	}

	if version < 1 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS schema_version (version INTEGER PRIMARY KEY);

			CREATE TABLE IF NOT EXISTS config (
				key   TEXT PRIMARY KEY,
				value TEXT NOT NULL
			);

			CREATE TABLE IF NOT EXISTS watchlist (
				type_id          INTEGER PRIMARY KEY,
				type_name        TEXT NOT NULL,
				added_at         TEXT NOT NULL,
				alert_min_margin REAL NOT NULL DEFAULT 0
			);

			CREATE TABLE IF NOT EXISTS scan_history (
				id         INTEGER PRIMARY KEY AUTOINCREMENT,
				timestamp  TEXT NOT NULL,
				tab        TEXT NOT NULL,
				system     TEXT NOT NULL,
				count      INTEGER NOT NULL,
				top_profit REAL NOT NULL
			);
			CREATE INDEX IF NOT EXISTS idx_scan_history_ts ON scan_history(timestamp);

			CREATE TABLE IF NOT EXISTS flip_results (
				id               INTEGER PRIMARY KEY AUTOINCREMENT,
				scan_id          INTEGER NOT NULL REFERENCES scan_history(id),
				type_id          INTEGER,
				type_name        TEXT,
				volume           REAL,
				buy_price        REAL,
				buy_station      TEXT,
				buy_system_name  TEXT,
				buy_system_id    INTEGER,
				sell_price       REAL,
				sell_station     TEXT,
				sell_system_name TEXT,
				sell_system_id   INTEGER,
				profit_per_unit  REAL,
				margin_percent   REAL,
				units_to_buy     INTEGER,
				buy_order_remain INTEGER,
				sell_order_remain INTEGER,
				total_profit     REAL,
				profit_per_jump  REAL,
				buy_jumps        INTEGER,
				sell_jumps       INTEGER,
				total_jumps      INTEGER
			);
			CREATE INDEX IF NOT EXISTS idx_flip_scan ON flip_results(scan_id);
			CREATE INDEX IF NOT EXISTS idx_flip_type ON flip_results(type_id);

			CREATE TABLE IF NOT EXISTS contract_results (
				id              INTEGER PRIMARY KEY AUTOINCREMENT,
				scan_id         INTEGER NOT NULL REFERENCES scan_history(id),
				contract_id     INTEGER,
				title           TEXT,
				price           REAL,
				market_value    REAL,
				profit          REAL,
				margin_percent  REAL,
				expected_profit REAL NOT NULL DEFAULT 0,
				expected_margin_percent REAL NOT NULL DEFAULT 0,
				sell_confidence REAL NOT NULL DEFAULT 0,
				est_liquidation_days REAL NOT NULL DEFAULT 0,
				conservative_value REAL NOT NULL DEFAULT 0,
				carry_cost REAL NOT NULL DEFAULT 0,
				volume          REAL,
				station_name    TEXT,
				system_name     TEXT NOT NULL DEFAULT '',
				region_name     TEXT NOT NULL DEFAULT '',
				liquidation_system_name TEXT NOT NULL DEFAULT '',
				liquidation_region_name TEXT NOT NULL DEFAULT '',
				liquidation_jumps INTEGER NOT NULL DEFAULT 0,
				item_count      INTEGER,
				jumps           INTEGER,
				profit_per_jump REAL
			);
			CREATE INDEX IF NOT EXISTS idx_contract_scan ON contract_results(scan_id);

			CREATE TABLE IF NOT EXISTS station_cache (
				location_id INTEGER PRIMARY KEY,
				name        TEXT NOT NULL
			);

			INSERT OR IGNORE INTO schema_version (version) VALUES (1);
		`)
		if err != nil {
			return fmt.Errorf("migration v1: %w", err)
		}
		logger.Info("DB", "Applied migration v1")
	}

	if version < 2 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS market_history (
				region_id   INTEGER NOT NULL,
				type_id     INTEGER NOT NULL,
				date        TEXT NOT NULL,
				average     REAL,
				highest     REAL,
				lowest      REAL,
				volume      INTEGER,
				order_count INTEGER,
				PRIMARY KEY (region_id, type_id, date)
			);

			CREATE TABLE IF NOT EXISTS market_history_meta (
				region_id  INTEGER NOT NULL,
				type_id    INTEGER NOT NULL,
				updated_at TEXT NOT NULL,
				PRIMARY KEY (region_id, type_id)
			);

			INSERT OR IGNORE INTO schema_version (version) VALUES (2);
		`)
		if err != nil {
			return fmt.Errorf("migration v2: %w", err)
		}
		logger.Info("DB", "Applied migration v2 (market history)")
	}

	if version < 3 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS auth_session (
				id              INTEGER PRIMARY KEY DEFAULT 1,
				character_id    INTEGER NOT NULL,
				character_name  TEXT NOT NULL,
				access_token    TEXT NOT NULL,
				refresh_token   TEXT NOT NULL,
				expires_at      INTEGER NOT NULL
			);

			INSERT OR IGNORE INTO schema_version (version) VALUES (3);
		`)
		if err != nil {
			return fmt.Errorf("migration v3: %w", err)
		}
		logger.Info("DB", "Applied migration v3 (auth session)")
	}

	if version < 4 {
		_, err := d.migrationExec(`
			ALTER TABLE scan_history ADD COLUMN params_json TEXT DEFAULT '{}';
			ALTER TABLE scan_history ADD COLUMN total_profit REAL DEFAULT 0;
			ALTER TABLE scan_history ADD COLUMN duration_ms INTEGER DEFAULT 0;

			CREATE TABLE IF NOT EXISTS station_results (
				id           INTEGER PRIMARY KEY AUTOINCREMENT,
				scan_id      INTEGER NOT NULL REFERENCES scan_history(id),
				type_id      INTEGER,
				type_name    TEXT,
				buy_price    REAL,
				sell_price   REAL,
				margin       REAL,
				margin_pct   REAL,
				volume       REAL,
				buy_volume   REAL,
				sell_volume  REAL,
				station_id   INTEGER,
				station_name TEXT,
				cts          REAL,
				sds          INTEGER,
				period_roi   REAL,
				vwap         REAL,
				pvi          REAL,
				obds         REAL,
				bvs_ratio    REAL,
				dos          REAL
			);
			CREATE INDEX IF NOT EXISTS idx_station_scan ON station_results(scan_id);

			INSERT OR IGNORE INTO schema_version (version) VALUES (4);
		`)
		if err != nil {
			return fmt.Errorf("migration v4: %w", err)
		}
		logger.Info("DB", "Applied migration v4 (scan history)")
	}

	if version < 5 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS demand_region_cache (
				region_id      INTEGER PRIMARY KEY,
				region_name    TEXT NOT NULL,
				hot_score      REAL NOT NULL DEFAULT 0,
				status         TEXT NOT NULL DEFAULT 'normal',
				kills_today    INTEGER NOT NULL DEFAULT 0,
				kills_baseline INTEGER NOT NULL DEFAULT 0,
				isk_destroyed  REAL NOT NULL DEFAULT 0,
				active_players INTEGER NOT NULL DEFAULT 0,
				top_ships      TEXT DEFAULT '[]',
				stats_json     TEXT DEFAULT '{}',
				updated_at     TEXT NOT NULL
			);

			CREATE TABLE IF NOT EXISTS demand_item_cache (
				id             INTEGER PRIMARY KEY AUTOINCREMENT,
				region_id      INTEGER NOT NULL,
				type_id        INTEGER NOT NULL,
				type_name      TEXT,
				group_id       INTEGER,
				group_name     TEXT,
				losses_per_day INTEGER NOT NULL DEFAULT 0,
				demand_score   REAL NOT NULL DEFAULT 0,
				updated_at     TEXT NOT NULL,
				UNIQUE(region_id, type_id)
			);
			CREATE INDEX IF NOT EXISTS idx_demand_item_region ON demand_item_cache(region_id);
			CREATE INDEX IF NOT EXISTS idx_demand_item_score ON demand_item_cache(demand_score DESC);

			INSERT OR IGNORE INTO schema_version (version) VALUES (5);
		`)
		if err != nil {
			return fmt.Errorf("migration v5: %w", err)
		}
		logger.Info("DB", "Applied migration v5 (demand cache)")
	}

	// v6: ensure station_results exists (v4 may have failed after ALTER TABLE if columns already existed)
	if version < 6 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS station_results (
				id           INTEGER PRIMARY KEY AUTOINCREMENT,
				scan_id      INTEGER NOT NULL REFERENCES scan_history(id),
				type_id      INTEGER,
				type_name    TEXT,
				buy_price    REAL,
				sell_price   REAL,
				margin       REAL,
				margin_pct   REAL,
				volume       REAL,
				buy_volume   REAL,
				sell_volume  REAL,
				station_id   INTEGER,
				station_name TEXT,
				cts          REAL,
				sds          INTEGER,
				period_roi   REAL,
				vwap         REAL,
				pvi          REAL,
				obds         REAL,
				bvs_ratio    REAL,
				dos          REAL
			);
			CREATE INDEX IF NOT EXISTS idx_station_scan ON station_results(scan_id);
			INSERT OR IGNORE INTO schema_version (version) VALUES (6);
		`)
		if err != nil {
			return fmt.Errorf("migration v6: %w", err)
		}
		logger.Info("DB", "Applied migration v6 (station_results ensure)")
	}

	if version < 7 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS demand_fitting_cache (
				region_id        INTEGER NOT NULL,
				type_id          INTEGER NOT NULL,
				type_name        TEXT,
				category         TEXT NOT NULL,
				total_destroyed  INTEGER NOT NULL DEFAULT 0,
				killmail_count   INTEGER NOT NULL DEFAULT 0,
				avg_per_killmail REAL NOT NULL DEFAULT 0,
				est_daily_demand REAL NOT NULL DEFAULT 0,
				sampled_kills    INTEGER NOT NULL DEFAULT 0,
				total_kills_24h  INTEGER NOT NULL DEFAULT 0,
				updated_at       TEXT NOT NULL,
				PRIMARY KEY (region_id, type_id)
			);
			CREATE INDEX IF NOT EXISTS idx_demand_fitting_region ON demand_fitting_cache(region_id);
			CREATE INDEX IF NOT EXISTS idx_demand_fitting_demand ON demand_fitting_cache(est_daily_demand DESC);

			INSERT OR IGNORE INTO schema_version (version) VALUES (7);
		`)
		if err != nil {
			return fmt.Errorf("migration v7: %w", err)
		}
		logger.Info("DB", "Applied migration v7 (demand fitting cache)")
	}

	if version < 8 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS demand_history (
				region_id      INTEGER NOT NULL,
				snapshot_at    TEXT NOT NULL,
				hot_score      REAL NOT NULL,
				status         TEXT NOT NULL,
				kills_today    INTEGER NOT NULL,
				active_players INTEGER NOT NULL,
				PRIMARY KEY (region_id, snapshot_at)
			);
			CREATE INDEX IF NOT EXISTS idx_demand_history_region ON demand_history(region_id, snapshot_at);

			INSERT OR IGNORE INTO schema_version (version) VALUES (8);
		`)
		if err != nil {
			return fmt.Errorf("migration v8: %w", err)
		}
		logger.Info("DB", "Applied migration v8 (demand history)")
	}

	if version < 10 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS route_results (
				id               INTEGER PRIMARY KEY AUTOINCREMENT,
				scan_id          INTEGER NOT NULL REFERENCES scan_history(id),
				route_index      INTEGER NOT NULL DEFAULT 0,
				hop_index        INTEGER NOT NULL DEFAULT 0,
				system_name      TEXT,
				station_name     TEXT,
				dest_system_name TEXT,
				dest_station_name TEXT,
				type_name        TEXT,
				type_id          INTEGER,
				buy_price        REAL,
				sell_price       REAL,
				units            INTEGER,
				profit           REAL,
				jumps            INTEGER,
				total_profit     REAL,
				total_jumps      INTEGER,
				profit_per_jump  REAL,
				hop_count        INTEGER
			);
			CREATE INDEX IF NOT EXISTS idx_route_scan ON route_results(scan_id);

			INSERT OR IGNORE INTO schema_version (version) VALUES (10);
		`)
		if err != nil {
			return fmt.Errorf("migration v10: %w", err)
		}
		logger.Info("DB", "Applied migration v10 (route results)")
	}

	if version < 11 {
		// Extend station_results with execution-aware and daily-profit fields.
		// This keeps scan history consistent with current Station Trading model.
		stationCols := []struct {
			name string
			def  string
		}{
			{name: "daily_profit", def: "REAL NOT NULL DEFAULT 0"},
			{name: "real_profit", def: "REAL NOT NULL DEFAULT 0"},
			{name: "filled_qty", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "can_fill", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "expected_profit", def: "REAL NOT NULL DEFAULT 0"},
			{name: "expected_buy_price", def: "REAL NOT NULL DEFAULT 0"},
			{name: "expected_sell_price", def: "REAL NOT NULL DEFAULT 0"},
			{name: "slippage_buy_pct", def: "REAL NOT NULL DEFAULT 0"},
			{name: "slippage_sell_pct", def: "REAL NOT NULL DEFAULT 0"},
		}
		for _, c := range stationCols {
			if err := d.ensureTableColumn("station_results", c.name, c.def); err != nil {
				return fmt.Errorf("migration v11 add station_results.%s: %w", c.name, err)
			}
		}
		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (11);`); err != nil {
			return fmt.Errorf("migration v11: %w", err)
		}
		logger.Info("DB", "Applied migration v11 (station_results execution fields)")
	}

	if version < 12 {
		contractCols := []struct {
			name string
			def  string
		}{
			{name: "expected_profit", def: "REAL NOT NULL DEFAULT 0"},
			{name: "expected_margin_percent", def: "REAL NOT NULL DEFAULT 0"},
			{name: "sell_confidence", def: "REAL NOT NULL DEFAULT 0"},
			{name: "est_liquidation_days", def: "REAL NOT NULL DEFAULT 0"},
			{name: "conservative_value", def: "REAL NOT NULL DEFAULT 0"},
			{name: "carry_cost", def: "REAL NOT NULL DEFAULT 0"},
		}
		for _, c := range contractCols {
			if err := d.ensureTableColumn("contract_results", c.name, c.def); err != nil {
				return fmt.Errorf("migration v12 add contract_results.%s: %w", c.name, err)
			}
		}
		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (12);`); err != nil {
			return fmt.Errorf("migration v12: %w", err)
		}
		logger.Info("DB", "Applied migration v12 (contract_results long-horizon fields)")
	}

	if version < 13 {
		watchlistCols := []struct {
			name string
			def  string
		}{
			{name: "alert_enabled", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "alert_metric", def: "TEXT NOT NULL DEFAULT 'margin_percent'"},
			{name: "alert_threshold", def: "REAL NOT NULL DEFAULT 0"},
		}
		for _, c := range watchlistCols {
			if err := d.ensureTableColumn("watchlist", c.name, c.def); err != nil {
				return fmt.Errorf("migration v13 add watchlist.%s: %w", c.name, err)
			}
		}
		// Backfill legacy threshold into the new alert model.
		if _, err := d.migrationExec(`
			UPDATE watchlist
			   SET alert_enabled = CASE WHEN alert_min_margin > 0 THEN 1 ELSE 0 END,
			       alert_metric = 'margin_percent',
			       alert_threshold = CASE WHEN alert_min_margin > 0 THEN alert_min_margin ELSE 0 END
			 WHERE alert_threshold <= 0;
		`); err != nil {
			return fmt.Errorf("migration v13 backfill watchlist alerts: %w", err)
		}
		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (13);`); err != nil {
			return fmt.Errorf("migration v13: %w", err)
		}
		logger.Info("DB", "Applied migration v13 (watchlist alert model)")
	}

	if version < 14 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS alert_history (
				id                  INTEGER PRIMARY KEY AUTOINCREMENT,
				watchlist_type_id   INTEGER NOT NULL,
				type_name           TEXT NOT NULL,
				alert_metric        TEXT NOT NULL,
				alert_threshold     REAL NOT NULL,
				current_value       REAL NOT NULL,
				message             TEXT NOT NULL,
				channels_sent       TEXT NOT NULL,
				channels_failed     TEXT,
				sent_at             TEXT NOT NULL,
				scan_id             INTEGER,
				FOREIGN KEY (watchlist_type_id) REFERENCES watchlist(type_id) ON DELETE CASCADE
			);
			CREATE INDEX IF NOT EXISTS idx_alert_history_type ON alert_history(watchlist_type_id, sent_at DESC);
			CREATE INDEX IF NOT EXISTS idx_alert_history_time ON alert_history(sent_at DESC);
			CREATE INDEX IF NOT EXISTS idx_alert_history_scan ON alert_history(scan_id);

			INSERT OR IGNORE INTO schema_version (version) VALUES (14);
		`)
		if err != nil {
			return fmt.Errorf("migration v14: %w", err)
		}
		logger.Info("DB", "Applied migration v14 (alert history)")
	}

	if version < 15 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS auth_session_new (
				character_id    INTEGER PRIMARY KEY,
				character_name  TEXT NOT NULL,
				access_token    TEXT NOT NULL,
				refresh_token   TEXT NOT NULL,
				expires_at      INTEGER NOT NULL,
				is_active       INTEGER NOT NULL DEFAULT 0
			);

			INSERT OR REPLACE INTO auth_session_new (character_id, character_name, access_token, refresh_token, expires_at, is_active)
			SELECT
				character_id,
				character_name,
				access_token,
				refresh_token,
				expires_at,
				CASE WHEN id = 1 THEN 1 ELSE 0 END
			FROM auth_session;

			DROP TABLE auth_session;
			ALTER TABLE auth_session_new RENAME TO auth_session;

			-- Exactly one active character is preferred; ensure at least one.
			UPDATE auth_session
			   SET is_active = 1
			 WHERE character_id = (
				SELECT character_id
				  FROM auth_session
				 ORDER BY is_active DESC, character_id ASC
				 LIMIT 1
			 )
			   AND NOT EXISTS (
				SELECT 1 FROM auth_session WHERE is_active = 1
			 );

			CREATE UNIQUE INDEX IF NOT EXISTS idx_auth_session_active ON auth_session(is_active) WHERE is_active = 1;

			INSERT OR IGNORE INTO schema_version (version) VALUES (15);
		`)
		if err != nil {
			return fmt.Errorf("migration v15: %w", err)
		}
		logger.Info("DB", "Applied migration v15 (multi-character auth sessions)")
	}

	if version < 16 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS config_new (
				user_id TEXT NOT NULL,
				key     TEXT NOT NULL,
				value   TEXT NOT NULL,
				PRIMARY KEY (user_id, key)
			);

			INSERT OR IGNORE INTO config_new (user_id, key, value)
			SELECT 'default', key, value FROM config;

			DROP TABLE config;
			ALTER TABLE config_new RENAME TO config;

			ALTER TABLE watchlist RENAME TO watchlist_legacy;

			CREATE TABLE IF NOT EXISTS watchlist (
				user_id          TEXT NOT NULL,
				type_id          INTEGER NOT NULL,
				type_name        TEXT NOT NULL,
				added_at         TEXT NOT NULL,
				alert_min_margin REAL NOT NULL DEFAULT 0,
				alert_enabled    INTEGER NOT NULL DEFAULT 0,
				alert_metric     TEXT NOT NULL DEFAULT 'margin_percent',
				alert_threshold  REAL NOT NULL DEFAULT 0,
				PRIMARY KEY (user_id, type_id)
			);

			INSERT OR IGNORE INTO watchlist (
				user_id, type_id, type_name, added_at,
				alert_min_margin, alert_enabled, alert_metric, alert_threshold
			)
			SELECT
				'default', type_id, type_name, added_at,
				alert_min_margin, alert_enabled, alert_metric, alert_threshold
			FROM watchlist_legacy;

			CREATE INDEX IF NOT EXISTS idx_watchlist_user_added ON watchlist(user_id, added_at DESC);

			CREATE TABLE IF NOT EXISTS alert_history_new (
				id                  INTEGER PRIMARY KEY AUTOINCREMENT,
				user_id             TEXT NOT NULL,
				watchlist_type_id   INTEGER NOT NULL,
				type_name           TEXT NOT NULL,
				alert_metric        TEXT NOT NULL,
				alert_threshold     REAL NOT NULL,
				current_value       REAL NOT NULL,
				message             TEXT NOT NULL,
				channels_sent       TEXT NOT NULL,
				channels_failed     TEXT,
				sent_at             TEXT NOT NULL,
				scan_id             INTEGER,
				FOREIGN KEY (user_id, watchlist_type_id) REFERENCES watchlist(user_id, type_id) ON DELETE CASCADE
			);

			INSERT OR IGNORE INTO alert_history_new (
				user_id, watchlist_type_id, type_name, alert_metric, alert_threshold,
				current_value, message, channels_sent, channels_failed, sent_at, scan_id
			)
			SELECT
				'default', ah.watchlist_type_id, ah.type_name, ah.alert_metric, ah.alert_threshold,
				ah.current_value, ah.message, ah.channels_sent, ah.channels_failed, ah.sent_at, ah.scan_id
			FROM alert_history ah
			INNER JOIN watchlist_legacy w
				ON w.type_id = ah.watchlist_type_id;

			DROP TABLE alert_history;
			ALTER TABLE alert_history_new RENAME TO alert_history;
			CREATE INDEX IF NOT EXISTS idx_alert_history_user_type ON alert_history(user_id, watchlist_type_id, sent_at DESC);
			CREATE INDEX IF NOT EXISTS idx_alert_history_user_time ON alert_history(user_id, sent_at DESC);
			CREATE INDEX IF NOT EXISTS idx_alert_history_scan ON alert_history(scan_id);

			DROP TABLE watchlist_legacy;

			CREATE TABLE IF NOT EXISTS auth_session_new (
				user_id         TEXT NOT NULL,
				character_id    INTEGER NOT NULL,
				character_name  TEXT NOT NULL,
				access_token    TEXT NOT NULL,
				refresh_token   TEXT NOT NULL,
				expires_at      INTEGER NOT NULL,
				is_active       INTEGER NOT NULL DEFAULT 0,
				PRIMARY KEY (user_id, character_id)
			);

			INSERT OR REPLACE INTO auth_session_new (
				user_id, character_id, character_name, access_token, refresh_token, expires_at, is_active
			)
			SELECT
				'default', character_id, character_name, access_token, refresh_token, expires_at, is_active
			FROM auth_session;

			DROP TABLE auth_session;
			ALTER TABLE auth_session_new RENAME TO auth_session;
			CREATE UNIQUE INDEX IF NOT EXISTS idx_auth_session_active ON auth_session(user_id) WHERE is_active = 1;
			CREATE INDEX IF NOT EXISTS idx_auth_session_user ON auth_session(user_id, character_name, character_id);

			INSERT OR IGNORE INTO schema_version (version) VALUES (16);
		`)
		if err != nil {
			return fmt.Errorf("migration v16: %w", err)
		}
		logger.Info("DB", "Applied migration v16 (user-scoped auth/config/watchlist/alerts)")
	}

	if version < 17 {
		flipCols := []struct {
			name string
			def  string
		}{
			{name: "daily_volume", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "velocity", def: "REAL NOT NULL DEFAULT 0"},
			{name: "price_trend", def: "REAL NOT NULL DEFAULT 0"},
			{name: "s2b_per_day", def: "REAL NOT NULL DEFAULT 0"},
			{name: "bfs_per_day", def: "REAL NOT NULL DEFAULT 0"},
			{name: "s2b_bfs_ratio", def: "REAL NOT NULL DEFAULT 0"},
			{name: "daily_profit", def: "REAL NOT NULL DEFAULT 0"},
			{name: "real_profit", def: "REAL NOT NULL DEFAULT 0"},
			{name: "real_margin_percent", def: "REAL NOT NULL DEFAULT 0"},
			{name: "filled_qty", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "can_fill", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "expected_profit", def: "REAL NOT NULL DEFAULT 0"},
			{name: "expected_buy_price", def: "REAL NOT NULL DEFAULT 0"},
			{name: "expected_sell_price", def: "REAL NOT NULL DEFAULT 0"},
			{name: "slippage_buy_pct", def: "REAL NOT NULL DEFAULT 0"},
			{name: "slippage_sell_pct", def: "REAL NOT NULL DEFAULT 0"},
			{name: "history_available", def: "INTEGER NOT NULL DEFAULT 0"},
		}
		flipResultsExists, err := d.tableExists("flip_results")
		if err != nil {
			return fmt.Errorf("migration v17 check flip_results exists: %w", err)
		}
		if flipResultsExists {
			for _, c := range flipCols {
				if err := d.ensureTableColumn("flip_results", c.name, c.def); err != nil {
					return fmt.Errorf("migration v17 add flip_results.%s: %w", c.name, err)
				}
			}
		}

		stationCols := []struct {
			name string
			def  string
		}{
			{name: "s2b_per_day", def: "REAL NOT NULL DEFAULT 0"},
			{name: "bfs_per_day", def: "REAL NOT NULL DEFAULT 0"},
			{name: "s2b_bfs_ratio", def: "REAL NOT NULL DEFAULT 0"},
			{name: "real_margin_percent", def: "REAL NOT NULL DEFAULT 0"},
			{name: "history_available", def: "INTEGER NOT NULL DEFAULT 0"},
		}
		stationResultsExists, err := d.tableExists("station_results")
		if err != nil {
			return fmt.Errorf("migration v17 check station_results exists: %w", err)
		}
		if stationResultsExists {
			for _, c := range stationCols {
				if err := d.ensureTableColumn("station_results", c.name, c.def); err != nil {
					return fmt.Errorf("migration v17 add station_results.%s: %w", c.name, err)
				}
			}
		}

		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (17);`); err != nil {
			return fmt.Errorf("migration v17: %w", err)
		}
		logger.Info("DB", "Applied migration v17 (scan history liquidity + execution fields)")
	}

	if version < 18 {
		// Extend station_results with full metric fields that were previously
		// computed at scan time but not persisted to the database.
		stationCols := []struct {
			name string
			def  string
		}{
			{name: "profit_per_unit", def: "REAL NOT NULL DEFAULT 0"},
			{name: "total_profit", def: "REAL NOT NULL DEFAULT 0"},
			{name: "roi", def: "REAL NOT NULL DEFAULT 0"},
			{name: "now_roi", def: "REAL NOT NULL DEFAULT 0"},
			{name: "capital_required", def: "REAL NOT NULL DEFAULT 0"},
			{name: "ci", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "buy_order_count", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "sell_order_count", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "buy_units_per_day", def: "REAL NOT NULL DEFAULT 0"},
			{name: "sell_units_per_day", def: "REAL NOT NULL DEFAULT 0"},
			{name: "avg_price", def: "REAL NOT NULL DEFAULT 0"},
			{name: "price_high", def: "REAL NOT NULL DEFAULT 0"},
			{name: "price_low", def: "REAL NOT NULL DEFAULT 0"},
			{name: "confidence_score", def: "REAL NOT NULL DEFAULT 0"},
			{name: "confidence_label", def: "TEXT NOT NULL DEFAULT ''"},
			{name: "has_execution_evidence", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "is_extreme_price", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "is_high_risk", def: "INTEGER NOT NULL DEFAULT 0"},
		}
		stationResultsExists, err := d.tableExists("station_results")
		if err != nil {
			return fmt.Errorf("migration v18 check station_results exists: %w", err)
		}
		if stationResultsExists {
			for _, c := range stationCols {
				if err := d.ensureTableColumn("station_results", c.name, c.def); err != nil {
					return fmt.Errorf("migration v18 add station_results.%s: %w", c.name, err)
				}
			}
		}
		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (18);`); err != nil {
			return fmt.Errorf("migration v18: %w", err)
		}
		logger.Info("DB", "Applied migration v18 (station_results full metric persistence)")
	}

	if version < 19 {
		contractCols := []struct {
			name string
			def  string
		}{
			{name: "system_name", def: "TEXT NOT NULL DEFAULT ''"},
			{name: "region_name", def: "TEXT NOT NULL DEFAULT ''"},
		}
		contractResultsExists, err := d.tableExists("contract_results")
		if err != nil {
			return fmt.Errorf("migration v19 check contract_results exists: %w", err)
		}
		if contractResultsExists {
			for _, c := range contractCols {
				if err := d.ensureTableColumn("contract_results", c.name, c.def); err != nil {
					return fmt.Errorf("migration v19 add contract_results.%s: %w", c.name, err)
				}
			}
		}
		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (19);`); err != nil {
			return fmt.Errorf("migration v19: %w", err)
		}
		logger.Info("DB", "Applied migration v19 (contract system/region persistence)")
	}

	if version < 20 {
		flipCols := []struct {
			name string
			def  string
		}{
			{name: "best_ask_price", def: "REAL NOT NULL DEFAULT 0"},
			{name: "best_bid_price", def: "REAL NOT NULL DEFAULT 0"},
			{name: "best_ask_qty", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "best_bid_qty", def: "INTEGER NOT NULL DEFAULT 0"},
		}
		flipResultsExists, err := d.tableExists("flip_results")
		if err != nil {
			return fmt.Errorf("migration v20 check flip_results exists: %w", err)
		}
		if flipResultsExists {
			for _, c := range flipCols {
				if err := d.ensureTableColumn("flip_results", c.name, c.def); err != nil {
					return fmt.Errorf("migration v20 add flip_results.%s: %w", c.name, err)
				}
			}
		}
		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (20);`); err != nil {
			return fmt.Errorf("migration v20: %w", err)
		}
		logger.Info("DB", "Applied migration v20 (flip_results L1 price/qty fields)")
	}

	if version < 21 {
		contractCols := []struct {
			name string
			def  string
		}{
			{name: "liquidation_system_name", def: "TEXT NOT NULL DEFAULT ''"},
			{name: "liquidation_region_name", def: "TEXT NOT NULL DEFAULT ''"},
			{name: "liquidation_jumps", def: "INTEGER NOT NULL DEFAULT 0"},
		}
		contractResultsExists, err := d.tableExists("contract_results")
		if err != nil {
			return fmt.Errorf("migration v21 check contract_results exists: %w", err)
		}
		if contractResultsExists {
			for _, c := range contractCols {
				if err := d.ensureTableColumn("contract_results", c.name, c.def); err != nil {
					return fmt.Errorf("migration v21 add contract_results.%s: %w", c.name, err)
				}
			}
		}
		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (21);`); err != nil {
			return fmt.Errorf("migration v21: %w", err)
		}
		logger.Info("DB", "Applied migration v21 (contract liquidation destination persistence)")
	}

	if version < 22 {
		stationCols := []struct {
			name string
			def  string
		}{
			{name: "system_id", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "region_id", def: "INTEGER NOT NULL DEFAULT 0"},
		}
		stationResultsExists, err := d.tableExists("station_results")
		if err != nil {
			return fmt.Errorf("migration v22 check station_results exists: %w", err)
		}
		if stationResultsExists {
			for _, c := range stationCols {
				if err := d.ensureTableColumn("station_results", c.name, c.def); err != nil {
					return fmt.Errorf("migration v22 add station_results.%s: %w", c.name, err)
				}
			}
		}
		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (22);`); err != nil {
			return fmt.Errorf("migration v22: %w", err)
		}
		logger.Info("DB", "Applied migration v22 (station_results system/region persistence)")
	}

	if version < 23 {
		stationCols := []struct {
			name string
			def  string
		}{
			{name: "daily_volume", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "item_volume_m3", def: "REAL NOT NULL DEFAULT 0"},
		}
		stationResultsExists, err := d.tableExists("station_results")
		if err != nil {
			return fmt.Errorf("migration v23 check station_results exists: %w", err)
		}
		if stationResultsExists {
			for _, c := range stationCols {
				if err := d.ensureTableColumn("station_results", c.name, c.def); err != nil {
					return fmt.Errorf("migration v23 add station_results.%s: %w", c.name, err)
				}
			}
		}
		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (23);`); err != nil {
			return fmt.Errorf("migration v23: %w", err)
		}
		logger.Info("DB", "Applied migration v23 (station_results daily volume/item volume split)")
	}

	if version < 24 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS user_trade_state (
				user_id        TEXT NOT NULL,
				tab            TEXT NOT NULL,
				type_id        INTEGER NOT NULL,
				station_id     INTEGER NOT NULL,
				region_id      INTEGER NOT NULL DEFAULT 0,
				mode           TEXT NOT NULL,
				until_revision INTEGER NOT NULL DEFAULT 0,
				updated_at     TEXT NOT NULL,
				PRIMARY KEY (user_id, tab, type_id, station_id, region_id)
			);
			CREATE INDEX IF NOT EXISTS idx_trade_state_user_tab ON user_trade_state(user_id, tab, updated_at DESC);
			CREATE INDEX IF NOT EXISTS idx_trade_state_user_mode ON user_trade_state(user_id, tab, mode, updated_at DESC);
			INSERT OR IGNORE INTO schema_version (version) VALUES (24);
		`)
		if err != nil {
			return fmt.Errorf("migration v24: %w", err)
		}
		logger.Info("DB", "Applied migration v24 (user trade-state persistence)")
	}

	if version < 25 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS industry_projects (
				id          INTEGER PRIMARY KEY AUTOINCREMENT,
				user_id     TEXT NOT NULL,
				name        TEXT NOT NULL,
				status      TEXT NOT NULL DEFAULT 'draft',
				strategy    TEXT NOT NULL DEFAULT 'balanced',
				notes       TEXT NOT NULL DEFAULT '',
				params_json TEXT NOT NULL DEFAULT '{}',
				created_at  TEXT NOT NULL,
				updated_at  TEXT NOT NULL
			);
			CREATE INDEX IF NOT EXISTS idx_industry_projects_user_updated
				ON industry_projects(user_id, updated_at DESC);
			CREATE INDEX IF NOT EXISTS idx_industry_projects_user_status
				ON industry_projects(user_id, status, updated_at DESC);

			CREATE TABLE IF NOT EXISTS industry_tasks (
				id               INTEGER PRIMARY KEY AUTOINCREMENT,
				user_id          TEXT NOT NULL,
				project_id       INTEGER NOT NULL REFERENCES industry_projects(id) ON DELETE CASCADE,
				parent_task_id   INTEGER NOT NULL DEFAULT 0,
				name             TEXT NOT NULL,
				activity         TEXT NOT NULL,
				product_type_id  INTEGER NOT NULL DEFAULT 0,
				target_runs      INTEGER NOT NULL DEFAULT 0,
				planned_start    TEXT NOT NULL DEFAULT '',
				planned_end      TEXT NOT NULL DEFAULT '',
				priority         INTEGER NOT NULL DEFAULT 0,
				status           TEXT NOT NULL DEFAULT 'planned',
				constraints_json TEXT NOT NULL DEFAULT '{}',
				created_at       TEXT NOT NULL,
				updated_at       TEXT NOT NULL
			);
			CREATE INDEX IF NOT EXISTS idx_industry_tasks_user_project
				ON industry_tasks(user_id, project_id, updated_at DESC);
			CREATE INDEX IF NOT EXISTS idx_industry_tasks_user_status
				ON industry_tasks(user_id, project_id, status, priority DESC, updated_at DESC);

			CREATE TABLE IF NOT EXISTS industry_jobs (
				id               INTEGER PRIMARY KEY AUTOINCREMENT,
				user_id          TEXT NOT NULL,
				project_id       INTEGER NOT NULL REFERENCES industry_projects(id) ON DELETE CASCADE,
				task_id          INTEGER NOT NULL DEFAULT 0,
				character_id     INTEGER NOT NULL DEFAULT 0,
				facility_id      INTEGER NOT NULL DEFAULT 0,
				activity         TEXT NOT NULL,
				runs             INTEGER NOT NULL DEFAULT 0,
				duration_seconds INTEGER NOT NULL DEFAULT 0,
				cost_isk         REAL NOT NULL DEFAULT 0,
				status           TEXT NOT NULL DEFAULT 'planned',
				started_at       TEXT NOT NULL DEFAULT '',
				finished_at      TEXT NOT NULL DEFAULT '',
				external_job_id  INTEGER NOT NULL DEFAULT 0,
				notes            TEXT NOT NULL DEFAULT '',
				created_at       TEXT NOT NULL,
				updated_at       TEXT NOT NULL
			);
			CREATE INDEX IF NOT EXISTS idx_industry_jobs_user_project
				ON industry_jobs(user_id, project_id, updated_at DESC);
			CREATE INDEX IF NOT EXISTS idx_industry_jobs_user_status
				ON industry_jobs(user_id, status, updated_at DESC);
			CREATE INDEX IF NOT EXISTS idx_industry_jobs_user_task
				ON industry_jobs(user_id, project_id, task_id, updated_at DESC);

			CREATE TABLE IF NOT EXISTS industry_material_plan (
				id            INTEGER PRIMARY KEY AUTOINCREMENT,
				user_id       TEXT NOT NULL,
				project_id    INTEGER NOT NULL REFERENCES industry_projects(id) ON DELETE CASCADE,
				task_id       INTEGER NOT NULL DEFAULT 0,
				type_id       INTEGER NOT NULL,
				type_name     TEXT NOT NULL DEFAULT '',
				required_qty  INTEGER NOT NULL DEFAULT 0,
				available_qty INTEGER NOT NULL DEFAULT 0,
				buy_qty       INTEGER NOT NULL DEFAULT 0,
				build_qty     INTEGER NOT NULL DEFAULT 0,
				unit_cost_isk REAL NOT NULL DEFAULT 0,
				source        TEXT NOT NULL DEFAULT 'market',
				updated_at    TEXT NOT NULL
			);
			CREATE UNIQUE INDEX IF NOT EXISTS uq_industry_material_plan_user_scope
				ON industry_material_plan(user_id, project_id, task_id, type_id);
			CREATE INDEX IF NOT EXISTS idx_industry_material_plan_user_project
				ON industry_material_plan(user_id, project_id, updated_at DESC);

			CREATE TABLE IF NOT EXISTS industry_blueprint_pool (
				id               INTEGER PRIMARY KEY AUTOINCREMENT,
				user_id          TEXT NOT NULL,
				project_id       INTEGER NOT NULL REFERENCES industry_projects(id) ON DELETE CASCADE,
				blueprint_type_id INTEGER NOT NULL,
				blueprint_name   TEXT NOT NULL DEFAULT '',
				location_id      INTEGER NOT NULL DEFAULT 0,
				quantity         INTEGER NOT NULL DEFAULT 0,
				me               INTEGER NOT NULL DEFAULT 0,
				te               INTEGER NOT NULL DEFAULT 0,
				is_bpo           INTEGER NOT NULL DEFAULT 1,
				available_runs   INTEGER NOT NULL DEFAULT 0,
				updated_at       TEXT NOT NULL
			);
			CREATE UNIQUE INDEX IF NOT EXISTS uq_industry_blueprint_pool_user_scope
				ON industry_blueprint_pool(user_id, project_id, blueprint_type_id, location_id, is_bpo);
			CREATE INDEX IF NOT EXISTS idx_industry_blueprint_pool_user_project
				ON industry_blueprint_pool(user_id, project_id, updated_at DESC);

			INSERT OR IGNORE INTO schema_version (version) VALUES (25);
		`)
		if err != nil {
			return fmt.Errorf("migration v25: %w", err)
		}
		logger.Info("DB", "Applied migration v25 (industry ledger foundation)")
	}

	if version < 26 {
		tx, err := d.sql.Begin()
		if err != nil {
			return fmt.Errorf("migration v26 begin: %w", err)
		}
		defer tx.Rollback()

		if _, err := tx.Exec(`ALTER TABLE industry_jobs RENAME TO industry_jobs_legacy_v26;`); err != nil {
			return fmt.Errorf("migration v26 rename jobs: %w", err)
		}
		if _, err := tx.Exec(`ALTER TABLE industry_tasks RENAME TO industry_tasks_legacy_v26;`); err != nil {
			return fmt.Errorf("migration v26 rename tasks: %w", err)
		}
		if _, err := tx.Exec(`
			DROP INDEX IF EXISTS idx_industry_jobs_user_project;
			DROP INDEX IF EXISTS idx_industry_jobs_user_status;
			DROP INDEX IF EXISTS idx_industry_jobs_user_task;
			DROP INDEX IF EXISTS idx_industry_tasks_user_project;
			DROP INDEX IF EXISTS idx_industry_tasks_user_status;
		`); err != nil {
			return fmt.Errorf("migration v26 drop legacy indexes: %w", err)
		}

		if _, err := tx.Exec(`
			CREATE TABLE industry_tasks (
				id               INTEGER PRIMARY KEY AUTOINCREMENT,
				user_id          TEXT NOT NULL,
				project_id       INTEGER NOT NULL REFERENCES industry_projects(id) ON DELETE CASCADE,
				parent_task_id   INTEGER REFERENCES industry_tasks(id) ON DELETE SET NULL,
				name             TEXT NOT NULL,
				activity         TEXT NOT NULL,
				product_type_id  INTEGER NOT NULL DEFAULT 0,
				target_runs      INTEGER NOT NULL DEFAULT 0,
				planned_start    TEXT NOT NULL DEFAULT '',
				planned_end      TEXT NOT NULL DEFAULT '',
				priority         INTEGER NOT NULL DEFAULT 0,
				status           TEXT NOT NULL DEFAULT 'planned',
				constraints_json TEXT NOT NULL DEFAULT '{}',
				created_at       TEXT NOT NULL,
				updated_at       TEXT NOT NULL
			);
			CREATE INDEX idx_industry_tasks_user_project
				ON industry_tasks(user_id, project_id, updated_at DESC);
			CREATE INDEX idx_industry_tasks_user_status
				ON industry_tasks(user_id, project_id, status, priority DESC, updated_at DESC);
		`); err != nil {
			return fmt.Errorf("migration v26 create tasks: %w", err)
		}

		if _, err := tx.Exec(`
			INSERT INTO industry_tasks (
				id, user_id, project_id, parent_task_id, name, activity, product_type_id, target_runs,
				planned_start, planned_end, priority, status, constraints_json, created_at, updated_at
			)
			SELECT
				t.id,
				t.user_id,
				t.project_id,
				CASE
					WHEN t.parent_task_id > 0
					 AND EXISTS (
						SELECT 1
						  FROM industry_tasks_legacy_v26 p
						 WHERE p.id = t.parent_task_id
						   AND p.user_id = t.user_id
						   AND p.project_id = t.project_id
					 )
					THEN t.parent_task_id
					ELSE NULL
				END,
				t.name,
				t.activity,
				t.product_type_id,
				t.target_runs,
				t.planned_start,
				t.planned_end,
				t.priority,
				t.status,
				t.constraints_json,
				t.created_at,
				t.updated_at
			FROM industry_tasks_legacy_v26 t;
		`); err != nil {
			return fmt.Errorf("migration v26 copy tasks: %w", err)
		}

		if _, err := tx.Exec(`
			CREATE TABLE industry_jobs (
				id               INTEGER PRIMARY KEY AUTOINCREMENT,
				user_id          TEXT NOT NULL,
				project_id       INTEGER NOT NULL REFERENCES industry_projects(id) ON DELETE CASCADE,
				task_id          INTEGER REFERENCES industry_tasks(id) ON DELETE SET NULL,
				character_id     INTEGER NOT NULL DEFAULT 0,
				facility_id      INTEGER NOT NULL DEFAULT 0,
				activity         TEXT NOT NULL,
				runs             INTEGER NOT NULL DEFAULT 0,
				duration_seconds INTEGER NOT NULL DEFAULT 0,
				cost_isk         REAL NOT NULL DEFAULT 0,
				status           TEXT NOT NULL DEFAULT 'planned',
				started_at       TEXT NOT NULL DEFAULT '',
				finished_at      TEXT NOT NULL DEFAULT '',
				external_job_id  INTEGER NOT NULL DEFAULT 0,
				notes            TEXT NOT NULL DEFAULT '',
				created_at       TEXT NOT NULL,
				updated_at       TEXT NOT NULL
			);
			CREATE INDEX idx_industry_jobs_user_project
				ON industry_jobs(user_id, project_id, updated_at DESC);
			CREATE INDEX idx_industry_jobs_user_status
				ON industry_jobs(user_id, status, updated_at DESC);
			CREATE INDEX idx_industry_jobs_user_task
				ON industry_jobs(user_id, project_id, task_id, updated_at DESC);
		`); err != nil {
			return fmt.Errorf("migration v26 create jobs: %w", err)
		}

		if _, err := tx.Exec(`
			INSERT INTO industry_jobs (
				id, user_id, project_id, task_id, character_id, facility_id, activity, runs,
				duration_seconds, cost_isk, status, started_at, finished_at, external_job_id, notes, created_at, updated_at
			)
			SELECT
				j.id,
				j.user_id,
				j.project_id,
				CASE
					WHEN j.task_id > 0
					 AND EXISTS (
						SELECT 1
						  FROM industry_tasks t
						 WHERE t.id = j.task_id
						   AND t.user_id = j.user_id
						   AND t.project_id = j.project_id
					 )
					THEN j.task_id
					ELSE NULL
				END,
				j.character_id,
				j.facility_id,
				j.activity,
				j.runs,
				j.duration_seconds,
				j.cost_isk,
				j.status,
				j.started_at,
				j.finished_at,
				j.external_job_id,
				j.notes,
				j.created_at,
				j.updated_at
			FROM industry_jobs_legacy_v26 j;
		`); err != nil {
			return fmt.Errorf("migration v26 copy jobs: %w", err)
		}

		if _, err := tx.Exec(`DROP TABLE industry_jobs_legacy_v26;`); err != nil {
			return fmt.Errorf("migration v26 drop legacy jobs: %w", err)
		}
		if _, err := tx.Exec(`DROP TABLE industry_tasks_legacy_v26;`); err != nil {
			return fmt.Errorf("migration v26 drop legacy tasks: %w", err)
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO schema_version (version) VALUES (26);`); err != nil {
			return fmt.Errorf("migration v26 schema version: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("migration v26 commit: %w", err)
		}
		logger.Info("DB", "Applied migration v26 (industry task/job FK integrity)")
	}

	if version < 27 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS regional_day_results (
				id       INTEGER PRIMARY KEY AUTOINCREMENT,
				scan_id  INTEGER NOT NULL REFERENCES scan_history(id) ON DELETE CASCADE,
				row_json TEXT NOT NULL
			);
			CREATE INDEX IF NOT EXISTS idx_regional_day_scan ON regional_day_results(scan_id);

			INSERT OR IGNORE INTO schema_version (version) VALUES (27);
		`)
		if err != nil {
			return fmt.Errorf("migration v27: %w", err)
		}
		logger.Info("DB", "Applied migration v27 (regional day-trader history rows)")
	}

	if version < 28 {
		flipCols := []struct {
			name string
			def  string
		}{
			{name: "fill_time_days", def: "REAL NOT NULL DEFAULT 0"},
			{name: "liquidity_score", def: "REAL NOT NULL DEFAULT 0"},
			{name: "liquidity_label", def: "TEXT NOT NULL DEFAULT ''"},
			{name: "backtest_days", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "backtest_fill_rate", def: "REAL NOT NULL DEFAULT 0"},
			{name: "backtest_median_vol", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "character_assets", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "character_buy_orders", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "character_sell_orders", def: "INTEGER NOT NULL DEFAULT 0"},
		}
		flipResultsExists, err := d.tableExists("flip_results")
		if err != nil {
			return fmt.Errorf("migration v28 check flip_results exists: %w", err)
		}
		if flipResultsExists {
			for _, c := range flipCols {
				if err := d.ensureTableColumn("flip_results", c.name, c.def); err != nil {
					return fmt.Errorf("migration v28 add flip_results.%s: %w", c.name, err)
				}
			}
		}

		routeCols := []struct {
			name string
			def  string
		}{
			{name: "hop_daily_volume", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "hop_fill_time_days", def: "REAL NOT NULL DEFAULT 0"},
			{name: "hop_liquidity_score", def: "REAL NOT NULL DEFAULT 0"},
			{name: "hop_liquidity_label", def: "TEXT NOT NULL DEFAULT ''"},
			{name: "route_fill_time_days", def: "REAL NOT NULL DEFAULT 0"},
			{name: "route_liquidity_score", def: "REAL NOT NULL DEFAULT 0"},
			{name: "route_liquidity_label", def: "TEXT NOT NULL DEFAULT ''"},
			{name: "hauling_risk_known", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "hauling_danger", def: "TEXT NOT NULL DEFAULT ''"},
			{name: "hauling_kills", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "hauling_isk", def: "REAL NOT NULL DEFAULT 0"},
			{name: "hauling_risk_score", def: "REAL NOT NULL DEFAULT 0"},
		}
		routeResultsExists, err := d.tableExists("route_results")
		if err != nil {
			return fmt.Errorf("migration v28 check route_results exists: %w", err)
		}
		if routeResultsExists {
			for _, c := range routeCols {
				if err := d.ensureTableColumn("route_results", c.name, c.def); err != nil {
					return fmt.Errorf("migration v28 add route_results.%s: %w", c.name, err)
				}
			}
		}

		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (28);`); err != nil {
			return fmt.Errorf("migration v28: %w", err)
		}
		logger.Info("DB", "Applied migration v28 (liquidity, backtest, hauling risk fields)")
	}

	if version < 29 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS paper_trades (
				id                  INTEGER PRIMARY KEY AUTOINCREMENT,
				user_id             TEXT NOT NULL,
				status              TEXT NOT NULL DEFAULT 'planned',
				type_id             INTEGER NOT NULL,
				type_name           TEXT NOT NULL DEFAULT '',
				planned_quantity    INTEGER NOT NULL DEFAULT 0,
				actual_quantity     INTEGER NOT NULL DEFAULT 0,
				planned_buy_price   REAL NOT NULL DEFAULT 0,
				planned_sell_price  REAL NOT NULL DEFAULT 0,
				actual_buy_price    REAL NOT NULL DEFAULT 0,
				actual_sell_price   REAL NOT NULL DEFAULT 0,
				planned_profit_isk  REAL NOT NULL DEFAULT 0,
				planned_roi_percent REAL NOT NULL DEFAULT 0,
				fees_isk            REAL NOT NULL DEFAULT 0,
				hauling_cost_isk    REAL NOT NULL DEFAULT 0,
				buy_station         TEXT NOT NULL DEFAULT '',
				sell_station        TEXT NOT NULL DEFAULT '',
				buy_system_name     TEXT NOT NULL DEFAULT '',
				sell_system_name    TEXT NOT NULL DEFAULT '',
				buy_system_id       INTEGER NOT NULL DEFAULT 0,
				sell_system_id      INTEGER NOT NULL DEFAULT 0,
				buy_region_id       INTEGER NOT NULL DEFAULT 0,
				sell_region_id      INTEGER NOT NULL DEFAULT 0,
				buy_location_id     INTEGER NOT NULL DEFAULT 0,
				sell_location_id    INTEGER NOT NULL DEFAULT 0,
				volume_m3           REAL NOT NULL DEFAULT 0,
				notes               TEXT NOT NULL DEFAULT '',
				source              TEXT NOT NULL DEFAULT '',
				created_at          TEXT NOT NULL,
				updated_at          TEXT NOT NULL,
				closed_at           TEXT NOT NULL DEFAULT ''
			);
			CREATE INDEX IF NOT EXISTS idx_paper_trades_user_status_updated ON paper_trades(user_id, status, updated_at);
			CREATE INDEX IF NOT EXISTS idx_paper_trades_user_type ON paper_trades(user_id, type_id);
			INSERT OR IGNORE INTO schema_version (version) VALUES (29);
		`)
		if err != nil {
			return fmt.Errorf("migration v29: %w", err)
		}
		logger.Info("DB", "Applied migration v29 (paper trade journal)")
	}

	if version < 30 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS orderbook_snapshots (
				id                    INTEGER PRIMARY KEY AUTOINCREMENT,
				source                TEXT NOT NULL DEFAULT 'region',
				region_id             INTEGER NOT NULL DEFAULT 0,
				order_type            TEXT NOT NULL DEFAULT 'all',
				type_id               INTEGER NOT NULL DEFAULT 0,
				location_id           INTEGER NOT NULL DEFAULT 0,
				etag                  TEXT NOT NULL DEFAULT '',
				snapshot_hash         TEXT NOT NULL,
				captured_at           TEXT NOT NULL,
				last_seen_at          TEXT NOT NULL,
				expires_at            TEXT NOT NULL DEFAULT '',
				order_count           INTEGER NOT NULL DEFAULT 0,
				level_count           INTEGER NOT NULL DEFAULT 0,
				unique_type_count     INTEGER NOT NULL DEFAULT 0,
				unique_location_count INTEGER NOT NULL DEFAULT 0,
				UNIQUE(source, region_id, order_type, type_id, location_id, snapshot_hash)
			);
			CREATE INDEX IF NOT EXISTS idx_orderbook_snapshots_scope_time
				ON orderbook_snapshots(source, region_id, type_id, location_id, captured_at DESC);
			CREATE INDEX IF NOT EXISTS idx_orderbook_snapshots_type_time
				ON orderbook_snapshots(type_id, captured_at DESC);

			CREATE TABLE IF NOT EXISTS orderbook_levels (
				snapshot_id    INTEGER NOT NULL REFERENCES orderbook_snapshots(id) ON DELETE CASCADE,
				region_id      INTEGER NOT NULL DEFAULT 0,
				type_id        INTEGER NOT NULL,
				location_id    INTEGER NOT NULL DEFAULT 0,
				system_id      INTEGER NOT NULL DEFAULT 0,
				side           TEXT NOT NULL,
				price          REAL NOT NULL,
				volume_remain  INTEGER NOT NULL,
				order_count    INTEGER NOT NULL,
				PRIMARY KEY(snapshot_id, type_id, location_id, system_id, side, price)
			);
			CREATE INDEX IF NOT EXISTS idx_orderbook_levels_replay
				ON orderbook_levels(type_id, location_id, side, snapshot_id, price);
			CREATE INDEX IF NOT EXISTS idx_orderbook_levels_snapshot
				ON orderbook_levels(snapshot_id, type_id, side);

			INSERT OR IGNORE INTO schema_version (version) VALUES (30);
		`)
		if err != nil {
			return fmt.Errorf("migration v30: %w", err)
		}
		logger.Info("DB", "Applied migration v30 (historical orderbook snapshots)")
	}

	if version < 31 {
		routeCols := []struct {
			name string
			def  string
		}{
			{name: "hop_volume_m3", def: "REAL NOT NULL DEFAULT 0"},
			{name: "hop_cargo_m3", def: "REAL NOT NULL DEFAULT 0"},
			{name: "hop_cargo_trips", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "hop_execution_minutes", def: "REAL NOT NULL DEFAULT 0"},
			{name: "hop_profit_per_hour", def: "REAL NOT NULL DEFAULT 0"},
			{name: "route_cargo_m3", def: "REAL NOT NULL DEFAULT 0"},
			{name: "route_cargo_trips", def: "INTEGER NOT NULL DEFAULT 0"},
			{name: "route_execution_minutes", def: "REAL NOT NULL DEFAULT 0"},
			{name: "route_profit_per_hour", def: "REAL NOT NULL DEFAULT 0"},
			{name: "hauling_safety_multiplier", def: "REAL NOT NULL DEFAULT 0"},
		}
		routeResultsExists, err := d.tableExists("route_results")
		if err != nil {
			return fmt.Errorf("migration v31 check route_results exists: %w", err)
		}
		if routeResultsExists {
			for _, c := range routeCols {
				if err := d.ensureTableColumn("route_results", c.name, c.def); err != nil {
					return fmt.Errorf("migration v31 add route_results.%s: %w", c.name, err)
				}
			}
		}
		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (31);`); err != nil {
			return fmt.Errorf("migration v31: %w", err)
		}
		logger.Info("DB", "Applied migration v31 (route execution timing fields)")
	}

	if version < 32 {
		routeCols := []struct {
			name string
			def  string
		}{
			{name: "route_cargo_value_isk", def: "REAL NOT NULL DEFAULT 0"},
			{name: "courier_collateral_isk", def: "REAL NOT NULL DEFAULT 0"},
			{name: "courier_reward_floor_isk", def: "REAL NOT NULL DEFAULT 0"},
			{name: "courier_reward_per_jump_isk", def: "REAL NOT NULL DEFAULT 0"},
			{name: "courier_profit_after_reward_isk", def: "REAL NOT NULL DEFAULT 0"},
			{name: "courier_risk_premium_percent", def: "REAL NOT NULL DEFAULT 0"},
			{name: "courier_viable", def: "INTEGER NOT NULL DEFAULT 0"},
		}
		routeResultsExists, err := d.tableExists("route_results")
		if err != nil {
			return fmt.Errorf("migration v32 check route_results exists: %w", err)
		}
		if routeResultsExists {
			for _, c := range routeCols {
				if err := d.ensureTableColumn("route_results", c.name, c.def); err != nil {
					return fmt.Errorf("migration v32 add route_results.%s: %w", c.name, err)
				}
			}
		}
		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (32);`); err != nil {
			return fmt.Errorf("migration v32: %w", err)
		}
		logger.Info("DB", "Applied migration v32 (route courier collateral fields)")
	}

	if version < 33 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS achievements (
				user_id        TEXT NOT NULL,
				achievement_id TEXT NOT NULL,
				progress       INTEGER NOT NULL DEFAULT 0,
				unlocked_at    TEXT NOT NULL DEFAULT '',
				seen           INTEGER NOT NULL DEFAULT 0,
				created_at     TEXT NOT NULL,
				updated_at     TEXT NOT NULL,
				PRIMARY KEY (user_id, achievement_id)
			);
			CREATE INDEX IF NOT EXISTS idx_achievements_user_unlocked ON achievements(user_id, unlocked_at);
			CREATE INDEX IF NOT EXISTS idx_achievements_user_seen ON achievements(user_id, seen);
			INSERT OR IGNORE INTO schema_version (version) VALUES (33);
		`)
		if err != nil {
			return fmt.Errorf("migration v33: %w", err)
		}
		logger.Info("DB", "Applied migration v33 (achievements)")
	}

	if version < 34 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS wallet_transactions_archive (
				user_id         TEXT NOT NULL,
				character_id    INTEGER NOT NULL,
				transaction_id  INTEGER NOT NULL,
				date            TEXT NOT NULL,
				type_id         INTEGER NOT NULL DEFAULT 0,
				location_id     INTEGER NOT NULL DEFAULT 0,
				unit_price      REAL NOT NULL DEFAULT 0,
				quantity        INTEGER NOT NULL DEFAULT 0,
				is_buy          INTEGER NOT NULL DEFAULT 0,
				type_name       TEXT NOT NULL DEFAULT '',
				location_name   TEXT NOT NULL DEFAULT '',
				first_seen_at   TEXT NOT NULL,
				last_seen_at    TEXT NOT NULL,
				PRIMARY KEY (user_id, character_id, transaction_id)
			);
			CREATE INDEX IF NOT EXISTS idx_wallet_tx_archive_user_date
				ON wallet_transactions_archive(user_id, date DESC);
			CREATE INDEX IF NOT EXISTS idx_wallet_tx_archive_char_date
				ON wallet_transactions_archive(user_id, character_id, date DESC);
			CREATE INDEX IF NOT EXISTS idx_wallet_tx_archive_type
				ON wallet_transactions_archive(user_id, type_id, date DESC);

			CREATE TABLE IF NOT EXISTS wallet_journal_archive (
				user_id          TEXT NOT NULL,
				character_id     INTEGER NOT NULL,
				entry_id         INTEGER NOT NULL,
				date             TEXT NOT NULL,
				ref_type         TEXT NOT NULL DEFAULT '',
				first_party_id   INTEGER NOT NULL DEFAULT 0,
				second_party_id  INTEGER NOT NULL DEFAULT 0,
				amount           REAL NOT NULL DEFAULT 0,
				balance          REAL NOT NULL DEFAULT 0,
				reason           TEXT NOT NULL DEFAULT '',
				description      TEXT NOT NULL DEFAULT '',
				tax              REAL NOT NULL DEFAULT 0,
				tax_receiver_id  INTEGER NOT NULL DEFAULT 0,
				context_id       INTEGER NOT NULL DEFAULT 0,
				context_id_type  TEXT NOT NULL DEFAULT '',
				first_seen_at    TEXT NOT NULL,
				last_seen_at     TEXT NOT NULL,
				PRIMARY KEY (user_id, character_id, entry_id)
			);
			CREATE INDEX IF NOT EXISTS idx_wallet_journal_archive_user_date
				ON wallet_journal_archive(user_id, date DESC);
			CREATE INDEX IF NOT EXISTS idx_wallet_journal_archive_char_date
				ON wallet_journal_archive(user_id, character_id, date DESC);
			CREATE INDEX IF NOT EXISTS idx_wallet_journal_archive_ref
				ON wallet_journal_archive(user_id, ref_type, date DESC);

			CREATE TABLE IF NOT EXISTS wallet_archive_sync (
				user_id                   TEXT NOT NULL,
				character_id              INTEGER NOT NULL,
				transaction_synced_at      TEXT NOT NULL DEFAULT '',
				journal_synced_at          TEXT NOT NULL DEFAULT '',
				wallet_balance             REAL NOT NULL DEFAULT 0,
				wallet_balance_at          TEXT NOT NULL DEFAULT '',
				transaction_live_count      INTEGER NOT NULL DEFAULT 0,
				journal_live_count          INTEGER NOT NULL DEFAULT 0,
				transaction_limit_hit       INTEGER NOT NULL DEFAULT 0,
				journal_limit_hit           INTEGER NOT NULL DEFAULT 0,
				updated_at                 TEXT NOT NULL,
				PRIMARY KEY (user_id, character_id)
			);

			INSERT OR IGNORE INTO schema_version (version) VALUES (34);
		`)
		if err != nil {
			return fmt.Errorf("migration v34: %w", err)
		}
		logger.Info("DB", "Applied migration v34 (wallet ledger archive)")
	}

	if version < 35 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS orderbook_stats_cache (
				limit_count     INTEGER PRIMARY KEY,
				snapshot_count  INTEGER NOT NULL DEFAULT 0,
				max_snapshot_id INTEGER NOT NULL DEFAULT 0,
				payload_json    TEXT NOT NULL,
				computed_at     TEXT NOT NULL
			);

			INSERT OR IGNORE INTO schema_version (version) VALUES (35);
		`)
		if err != nil {
			return fmt.Errorf("migration v35: %w", err)
		}
		logger.Info("DB", "Applied migration v35 (orderbook stats cache)")
	}

	if version < 36 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS cockpit_preferences (
				user_id      TEXT PRIMARY KEY,
				payload_json TEXT NOT NULL,
				updated_at   TEXT NOT NULL
			);

			INSERT OR IGNORE INTO schema_version (version) VALUES (36);
		`)
		if err != nil {
			return fmt.Errorf("migration v36: %w", err)
		}
		logger.Info("DB", "Applied migration v36 (cockpit preferences)")
	}

	if version < 37 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS cockpit_loadouts (
				user_id      TEXT NOT NULL,
				loadout_id   TEXT NOT NULL,
				name         TEXT NOT NULL,
				payload_json TEXT NOT NULL,
				is_active    INTEGER NOT NULL DEFAULT 0,
				created_at   TEXT NOT NULL,
				updated_at   TEXT NOT NULL,
				PRIMARY KEY (user_id, loadout_id)
			);
			CREATE UNIQUE INDEX IF NOT EXISTS idx_cockpit_loadouts_active
				ON cockpit_loadouts(user_id)
				WHERE is_active = 1;

			INSERT OR IGNORE INTO cockpit_loadouts (user_id, loadout_id, name, payload_json, is_active, created_at, updated_at)
			SELECT user_id, 'default', 'Default cockpit', payload_json, 1, updated_at, updated_at
			FROM cockpit_preferences;

			INSERT OR IGNORE INTO schema_version (version) VALUES (37);
		`)
		if err != nil {
			return fmt.Errorf("migration v37: %w", err)
		}
		logger.Info("DB", "Applied migration v37 (cockpit loadouts)")
	}

	if version < 38 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS vault_state (
				user_id              TEXT PRIMARY KEY,
				mode                 TEXT NOT NULL,
				status               TEXT NOT NULL,
				schema_version       INTEGER NOT NULL DEFAULT 1,
				checkpoint_version   INTEGER NOT NULL DEFAULT 1,
				kdf_alg              TEXT NOT NULL DEFAULT '',
				kdf_salt             TEXT NOT NULL DEFAULT '',
				wrapped_key          TEXT NOT NULL,
				key_check            TEXT NOT NULL,
				plaintext_purged_at  TEXT NOT NULL DEFAULT '',
				created_at           TEXT NOT NULL,
				updated_at           TEXT NOT NULL
			);

			CREATE TABLE IF NOT EXISTS security_events (
				id          INTEGER PRIMARY KEY AUTOINCREMENT,
				user_id     TEXT NOT NULL,
				event_type  TEXT NOT NULL,
				detail      TEXT NOT NULL DEFAULT '',
				created_at  TEXT NOT NULL
			);
			CREATE INDEX IF NOT EXISTS idx_security_events_user_time ON security_events(user_id, created_at DESC);

			INSERT OR IGNORE INTO schema_version (version) VALUES (38);
		`)
		if err != nil {
			return fmt.Errorf("migration v38: %w", err)
		}
		logger.Info("DB", "Applied migration v38 (security vault)")
	}

	if version < 39 {
		for _, c := range []struct {
			table string
			name  string
			def   string
		}{
			{table: "wallet_archive_sync", name: "wallet_balance_private", def: "TEXT NOT NULL DEFAULT ''"},
			{table: "wallet_archive_sync", name: "total_sp_private", def: "TEXT NOT NULL DEFAULT ''"},
			{table: "wallet_archive_sync", name: "total_sp_at", def: "TEXT NOT NULL DEFAULT ''"},
		} {
			if err := d.ensureTableColumn(c.table, c.name, c.def); err != nil {
				return fmt.Errorf("migration v39 add %s.%s: %w", c.table, c.name, err)
			}
		}
		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (39);`); err != nil {
			return fmt.Errorf("migration v39: %w", err)
		}
		logger.Info("DB", "Applied migration v39 (private wallet balance and SP metrics)")
	}

	if version < 40 {
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS stockpiles (
				id                    INTEGER PRIMARY KEY AUTOINCREMENT,
				user_id               TEXT NOT NULL,
				name                  TEXT NOT NULL,
				source                TEXT NOT NULL CHECK(source IN ('character','corporation')),
				source_character_id   INTEGER,
				source_corporation_id INTEGER,
				station_id            INTEGER NOT NULL,
				created_at            TEXT NOT NULL,
				updated_at            TEXT NOT NULL,
				UNIQUE(user_id, name)
			);
			CREATE INDEX IF NOT EXISTS idx_stockpiles_user ON stockpiles(user_id);

			CREATE TABLE IF NOT EXISTS stockpile_items (
				id            INTEGER PRIMARY KEY AUTOINCREMENT,
				stockpile_id  INTEGER NOT NULL REFERENCES stockpiles(id) ON DELETE CASCADE,
				type_id       INTEGER NOT NULL,
				type_name     TEXT NOT NULL,
				threshold_qty INTEGER NOT NULL CHECK(threshold_qty >= 0),
				created_at    TEXT NOT NULL,
				UNIQUE(stockpile_id, type_id)
			);
			CREATE INDEX IF NOT EXISTS idx_stockpile_items_stockpile ON stockpile_items(stockpile_id);

			INSERT OR IGNORE INTO schema_version (version) VALUES (40);
		`)
		if err != nil {
			return fmt.Errorf("migration v40: %w", err)
		}
		logger.Info("DB", "Applied migration v40 (stockpile manager)")
	}

	if version < 41 {
		// Trade Journal — corp wallet archive + industry job archive.
		// Corp tables mirror the character wallet archive shape but are
		// keyed on (corporation_id, division) so we can UNION them into
		// the same FIFO pool at compute time.
		// Industry jobs archive persists completed jobs (ESI only serves
		// them for ~60d) so manufacturing P&L stays intact long-term.
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS corp_wallet_transactions_archive (
				user_id         TEXT NOT NULL,
				corporation_id  INTEGER NOT NULL,
				division        INTEGER NOT NULL,
				transaction_id  INTEGER NOT NULL,
				date            TEXT NOT NULL,
				type_id         INTEGER NOT NULL DEFAULT 0,
				location_id     INTEGER NOT NULL DEFAULT 0,
				unit_price      REAL NOT NULL DEFAULT 0,
				quantity        INTEGER NOT NULL DEFAULT 0,
				is_buy          INTEGER NOT NULL DEFAULT 0,
				type_name       TEXT NOT NULL DEFAULT '',
				location_name   TEXT NOT NULL DEFAULT '',
				first_seen_at   TEXT NOT NULL,
				last_seen_at    TEXT NOT NULL,
				PRIMARY KEY (user_id, corporation_id, division, transaction_id)
			);
			CREATE INDEX IF NOT EXISTS idx_corp_wallet_tx_archive_user_date
				ON corp_wallet_transactions_archive(user_id, date DESC);
			CREATE INDEX IF NOT EXISTS idx_corp_wallet_tx_archive_type
				ON corp_wallet_transactions_archive(user_id, type_id, date DESC);

			CREATE TABLE IF NOT EXISTS corp_wallet_journal_archive (
				user_id          TEXT NOT NULL,
				corporation_id   INTEGER NOT NULL,
				division         INTEGER NOT NULL,
				entry_id         INTEGER NOT NULL,
				date             TEXT NOT NULL,
				ref_type         TEXT NOT NULL DEFAULT '',
				first_party_id   INTEGER NOT NULL DEFAULT 0,
				second_party_id  INTEGER NOT NULL DEFAULT 0,
				amount           REAL NOT NULL DEFAULT 0,
				balance          REAL NOT NULL DEFAULT 0,
				reason           TEXT NOT NULL DEFAULT '',
				description      TEXT NOT NULL DEFAULT '',
				tax              REAL NOT NULL DEFAULT 0,
				tax_receiver_id  INTEGER NOT NULL DEFAULT 0,
				context_id       INTEGER NOT NULL DEFAULT 0,
				context_id_type  TEXT NOT NULL DEFAULT '',
				first_seen_at    TEXT NOT NULL,
				last_seen_at     TEXT NOT NULL,
				PRIMARY KEY (user_id, corporation_id, division, entry_id)
			);
			CREATE INDEX IF NOT EXISTS idx_corp_wallet_journal_archive_user_date
				ON corp_wallet_journal_archive(user_id, date DESC);
			CREATE INDEX IF NOT EXISTS idx_corp_wallet_journal_archive_ref
				ON corp_wallet_journal_archive(user_id, ref_type, date DESC);

			CREATE TABLE IF NOT EXISTS corp_wallet_archive_sync (
				user_id                TEXT NOT NULL,
				corporation_id         INTEGER NOT NULL,
				division               INTEGER NOT NULL,
				transaction_synced_at  TEXT NOT NULL DEFAULT '',
				journal_synced_at      TEXT NOT NULL DEFAULT '',
				transaction_live_count INTEGER NOT NULL DEFAULT 0,
				journal_live_count     INTEGER NOT NULL DEFAULT 0,
				transaction_limit_hit  INTEGER NOT NULL DEFAULT 0,
				journal_limit_hit      INTEGER NOT NULL DEFAULT 0,
				updated_at             TEXT NOT NULL,
				PRIMARY KEY (user_id, corporation_id, division)
			);

			CREATE TABLE IF NOT EXISTS industry_jobs_archive (
				user_id             TEXT NOT NULL,
				character_id        INTEGER NOT NULL,
				job_id              INTEGER NOT NULL,
				activity_id         INTEGER NOT NULL DEFAULT 0,
				blueprint_type_id   INTEGER NOT NULL DEFAULT 0,
				product_type_id     INTEGER NOT NULL DEFAULT 0,
				runs                INTEGER NOT NULL DEFAULT 0,
				install_cost        REAL NOT NULL DEFAULT 0,
				status              TEXT NOT NULL DEFAULT '',
				start_date          TEXT NOT NULL DEFAULT '',
				end_date            TEXT NOT NULL DEFAULT '',
				completed_date      TEXT NOT NULL DEFAULT '',
				successful_runs     INTEGER NOT NULL DEFAULT 0,
				product_type_name   TEXT NOT NULL DEFAULT '',
				external_job_id     INTEGER NOT NULL DEFAULT 0,
				first_seen_at       TEXT NOT NULL,
				last_seen_at        TEXT NOT NULL,
				PRIMARY KEY (user_id, character_id, job_id)
			);
			CREATE INDEX IF NOT EXISTS idx_industry_jobs_archive_product
				ON industry_jobs_archive(user_id, product_type_id, completed_date DESC);
			CREATE INDEX IF NOT EXISTS idx_industry_jobs_archive_activity
				ON industry_jobs_archive(user_id, activity_id, completed_date DESC);

		`)
		if err != nil {
			return fmt.Errorf("migration v41: %w", err)
		}
		if err := d.ensureTableColumn("wallet_archive_sync", "industry_synced_at", "TEXT NOT NULL DEFAULT ''"); err != nil {
			return fmt.Errorf("migration v41 add wallet_archive_sync.industry_synced_at: %w", err)
		}
		if err := d.ensureTableColumn("wallet_archive_sync", "industry_live_count", "INTEGER NOT NULL DEFAULT 0"); err != nil {
			return fmt.Errorf("migration v41 add wallet_archive_sync.industry_live_count: %w", err)
		}
		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (41)`); err != nil {
			return fmt.Errorf("migration v41 stamp: %w", err)
		}
		logger.Info("DB", "Applied migration v41 (trade journal: corp wallet + industry job archive)")
	}

	if version < 42 {
		// Expected-value tracking on industry tasks. Captured at plan time so
		// the Operations tab can answer "what is this project worth?" and
		// "am I about to sell below what I planned for?" months later, when
		// live market prices have drifted away from the numbers the build
		// decision was actually made on.
		//
		// Only OUTPUT tasks (the product the user intends to sell) carry
		// non-zero values; intermediate component/invention/copy tasks leave
		// them at 0 so a naive SUM over all tasks yields the correct project
		// revenue without needing an is_final flag.
		for _, c := range []struct{ name, def string }{
			// Net per-unit revenue assumed at plan time (after sales tax and
			// broker fee) — the sell-floor reference.
			{"expected_unit_revenue", "REAL NOT NULL DEFAULT 0"},
			// All-in per-unit build cost assumed at plan time (materials +
			// job costs + blueprint amortization) — the break-even floor.
			{"expected_unit_cost", "REAL NOT NULL DEFAULT 0"},
			// Units this task is expected to yield (runs × output per run).
			{"expected_output_qty", "INTEGER NOT NULL DEFAULT 0"},
		} {
			if err := d.ensureTableColumn("industry_tasks", c.name, c.def); err != nil {
				return fmt.Errorf("migration v42 add industry_tasks.%s: %w", c.name, err)
			}
		}
		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (42);`); err != nil {
			return fmt.Errorf("migration v42: %w", err)
		}
		logger.Info("DB", "Applied migration v42 (industry task expected-value tracking)")
	}

	if version < 43 {
		// Build favorites for the Discover scanner. Starred rows pin to the
		// top of a fresh scan so a proven earner never has to be re-found by
		// eye. Deliberately NOT the watchlist table: that one is keyed by
		// product type_id and carries price-alert thresholds — "warn me about
		// this price" is a different intent from "I build this".
		//
		// The primary key mirrors the frontend's row key. One BPO fans out to
		// several invention products, so the product and scan mode have to be
		// part of the identity: starring Warrior II must not star Hobgoblin II
		// off the same blueprint.
		if _, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS industry_blueprint_favorites (
				user_id           TEXT    NOT NULL,
				blueprint_type_id INTEGER NOT NULL,
				product_type_id   INTEGER NOT NULL,
				scan_mode         TEXT    NOT NULL,
				is_bpo            INTEGER NOT NULL DEFAULT 0,
				blueprint_name    TEXT    NOT NULL DEFAULT '',
				product_name      TEXT    NOT NULL DEFAULT '',
				added_at          TEXT    NOT NULL,
				PRIMARY KEY (user_id, blueprint_type_id, product_type_id, scan_mode)
			);
			CREATE INDEX IF NOT EXISTS idx_industry_favorites_user
				ON industry_blueprint_favorites(user_id, added_at DESC);
			INSERT OR IGNORE INTO schema_version (version) VALUES (43);
		`); err != nil {
			return fmt.Errorf("migration v43: %w", err)
		}
		logger.Info("DB", "Applied migration v43 (industry blueprint favorites)")
	}

	if version < 44 {
		// Hand-entered holdings for the Positions view.
		//
		// The FIFO engine can only see what ESI reports as a market
		// transaction, so loot, contract buys, corp transfers and anything
		// bought before the journal's history window are invisible to it —
		// exactly the stock a patient trader is most likely to be sitting on.
		// These rows fill that gap and are kept separate from the derived
		// ones: a manual entry never overwrites a real transaction, it just
		// appears alongside it with source="manual".
		if _, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS manual_positions (
				id           INTEGER PRIMARY KEY AUTOINCREMENT,
				user_id      TEXT    NOT NULL,
				type_id      INTEGER NOT NULL,
				type_name    TEXT    NOT NULL DEFAULT '',
				quantity     INTEGER NOT NULL,
				unit_cost    REAL    NOT NULL,
				target_price REAL    NOT NULL DEFAULT 0,
				acquired_at  TEXT    NOT NULL DEFAULT '',
				note         TEXT    NOT NULL DEFAULT '',
				created_at   TEXT    NOT NULL DEFAULT '',
				updated_at   TEXT    NOT NULL DEFAULT ''
			);
			CREATE INDEX IF NOT EXISTS idx_manual_positions_user
				ON manual_positions(user_id, type_id);
			INSERT OR IGNORE INTO schema_version (version) VALUES (44);
		`); err != nil {
			return fmt.Errorf("migration v44: %w", err)
		}
		logger.Info("DB", "Applied migration v44 (manual positions)")
	}

	if version < 45 {
		// The Today work order, and what was done with it.
		//
		// today_plan is a cache: one row per user, replaced wholesale on
		// each refresh, so the landing screen can paint from a single DB
		// read instead of waiting on the half-dozen ESI round trips that
		// built it.
		//
		// today_action_state is not a cache. Alongside done/skip it records
		// what the plan *predicted* at the moment the user acted, because
		// that is the only moment it can be recorded — once the plan is
		// replaced the projection is gone. Reconciling those projections
		// against realized journal outcomes is what lets Today be graded on
		// its own record rather than on its own optimism.
		if _, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS today_plan (
				user_id      TEXT PRIMARY KEY,
				generated_at TEXT NOT NULL,
				payload_json TEXT NOT NULL
			);
			CREATE TABLE IF NOT EXISTS today_action_state (
				user_id       TEXT    NOT NULL,
				action_id     TEXT    NOT NULL,
				mode          TEXT    NOT NULL,
				kind          TEXT    NOT NULL DEFAULT '',
				type_id       INTEGER NOT NULL DEFAULT 0,
				grade         TEXT    NOT NULL DEFAULT '',
				projected_isk REAL    NOT NULL DEFAULT 0,
				quantity      INTEGER NOT NULL DEFAULT 0,
				price         REAL    NOT NULL DEFAULT 0,
				acted_at      TEXT    NOT NULL DEFAULT '',
				PRIMARY KEY (user_id, action_id)
			);
			CREATE INDEX IF NOT EXISTS idx_today_action_state_acted
				ON today_action_state(user_id, acted_at);
			INSERT OR IGNORE INTO schema_version (version) VALUES (45);
		`); err != nil {
			return fmt.Errorf("migration v45: %w", err)
		}
		logger.Info("DB", "Applied migration v45 (today plan + action state)")
	}

	if version < 46 {
		// Per-type holding rules: the two reasons a thing you own should not
		// be sold today.
		//
		// A target price says "hold this until it is worth what I think it is
		// worth" — a seasonal item waiting on an event, a dip waiting to
		// recover. Until the market reaches it, Today has no business telling
		// you to list.
		//
		// A reserved quantity says "these are not stock" — the ships you
		// actually fly. It is a count rather than a flag because owning six
		// and flying two is the normal case, and a flag would make the other
		// four invisible.
		//
		// Keyed by type rather than by position id so a rule survives the FIFO
		// engine recomputing your holdings, and so it applies to derived and
		// hand-entered rows alike. manual_positions.target_price predates this
		// and only ever reached manual rows; nothing consumed it.
		if _, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS holding_rules (
				user_id           TEXT    NOT NULL,
				type_id           INTEGER NOT NULL,
				target_price      REAL    NOT NULL DEFAULT 0,
				target_percentile REAL    NOT NULL DEFAULT 0,
				target_basis      TEXT    NOT NULL DEFAULT '',
				reserved_qty      INTEGER NOT NULL DEFAULT 0,
				note              TEXT    NOT NULL DEFAULT '',
				updated_at        TEXT    NOT NULL DEFAULT '',
				PRIMARY KEY (user_id, type_id)
			);
			INSERT OR IGNORE INTO schema_version (version) VALUES (46);
		`); err != nil {
			return fmt.Errorf("migration v46: %w", err)
		}
		logger.Info("DB", "Applied migration v46 (holding rules)")
	}

	if version < 47 {
		// Derived price distribution per (region, type): roughly a dozen
		// floats standing in for a year of daily rows.
		//
		// The raw history cache is deliberately capped at 90 days because the
		// blueprint scanner holds every scanned type's series in memory at once
		// (see marketHistoryRetentionDays). A question about an annual cycle
		// cannot be answered from 90 days, and widening the raw cache to answer
		// it would multiply that scan's footprint by more than four.
		//
		// So the year is looked up from ESI when needed, reduced immediately to
		// the summary that actually gets used, and only the summary is kept:
		// ~250 bytes against ~32 KB of rows. Refreshed daily, because ESI's own
		// history expires daily and a percentile does not move meaningfully
		// inside one.
		if _, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS price_percentile_cache (
				region_id   INTEGER NOT NULL,
				type_id     INTEGER NOT NULL,
				computed_at TEXT    NOT NULL,
				payload_json TEXT   NOT NULL,
				PRIMARY KEY (region_id, type_id)
			);
			CREATE INDEX IF NOT EXISTS idx_price_percentile_computed
				ON price_percentile_cache(computed_at);
			INSERT OR IGNORE INTO schema_version (version) VALUES (47);
		`); err != nil {
			return fmt.Errorf("migration v47: %w", err)
		}
		logger.Info("DB", "Applied migration v47 (price percentile cache)")
	}

	if version < 48 {
		// Widen the percentile cache into a general "facts derived from a
		// year of prices" cache.
		//
		// The percentile summary and the recovery fit are two answers to the
		// same expensive question -- give me this item's price series -- and
		// computing them separately meant two ESI round trips for one fetch's
		// worth of data. They now share a row.
		//
		// Recovery in particular needed this. engine.CalcRecoveryOutlook fits a
		// 180-day trend, and its caller read the 90-day raw cache: on a cache
		// hit it saw 90 days and on a miss it saw the full ~390 that ESI
		// returns, so the quality of a hold-or-cut verdict depended on whether
		// something else had warmed the cache. Sourcing it here makes it
		// consistently the full window.
		//
		// The old table is dropped rather than migrated: it is a cache, it was
		// a day old, and it rebuilds on demand.
		if _, err := d.migrationExec(`
			DROP TABLE IF EXISTS price_percentile_cache;
			CREATE TABLE IF NOT EXISTS market_derived_cache (
				region_id    INTEGER NOT NULL,
				type_id      INTEGER NOT NULL,
				computed_at  TEXT    NOT NULL,
				payload_json TEXT    NOT NULL,
				PRIMARY KEY (region_id, type_id)
			);
			CREATE INDEX IF NOT EXISTS idx_market_derived_computed
				ON market_derived_cache(computed_at);
			INSERT OR IGNORE INTO schema_version (version) VALUES (48);
		`); err != nil {
			return fmt.Errorf("migration v48: %w", err)
		}
		logger.Info("DB", "Applied migration v48 (market derived cache)")
	}

	if version < 49 {
		// The accumulate sweep's last result, one row per user and region.
		//
		// Stored whole rather than as a results table like flip_results and
		// friends: nothing queries individual rows, both the tab and Today's
		// roll-up want the same ranked payload, and a sweep is a single
		// point-in-time verdict rather than a set of records to join against.
		if _, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS accumulate_scan (
				user_id      TEXT    NOT NULL,
				region_id    INTEGER NOT NULL,
				generated_at TEXT    NOT NULL,
				payload_json TEXT    NOT NULL,
				PRIMARY KEY (user_id, region_id)
			);
			INSERT OR IGNORE INTO schema_version (version) VALUES (49);
		`); err != nil {
			return fmt.Errorf("migration v49: %w", err)
		}
		logger.Info("DB", "Applied migration v49 (accumulate scan)")
	}

	if version < 50 {
		// Corp industry jobs land in industry_jobs_archive keyed by their
		// *installer* character, not by the corporation — job IDs are
		// globally unique and the PK is (user_id, character_id, job_id), so
		// the same job seen from the character endpoint and from the corp
		// endpoint upserts into one row and cannot be counted twice.
		// corporation_id is provenance only.
		if err := d.ensureTableColumn("industry_jobs_archive", "corporation_id", "INTEGER NOT NULL DEFAULT 0"); err != nil {
			return fmt.Errorf("migration v50 add industry_jobs_archive.corporation_id: %w", err)
		}
		// Industry freshness has to be tracked apart from wallet freshness:
		// several endpoints stamp transaction_synced_at without doing any
		// industry work, so it can never be used to tell whether industry
		// jobs have ever been pulled.
		if err := d.ensureTableColumn("corp_wallet_archive_sync", "industry_synced_at", "TEXT NOT NULL DEFAULT ''"); err != nil {
			return fmt.Errorf("migration v50 add corp_wallet_archive_sync.industry_synced_at: %w", err)
		}
		if err := d.ensureTableColumn("corp_wallet_archive_sync", "industry_live_count", "INTEGER NOT NULL DEFAULT 0"); err != nil {
			return fmt.Errorf("migration v50 add corp_wallet_archive_sync.industry_live_count: %w", err)
		}
		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (50);`); err != nil {
			return fmt.Errorf("migration v50: %w", err)
		}
		logger.Info("DB", "Applied migration v50 (corp industry jobs + per-kind sync freshness)")
	}

	if version < 51 {
		// The order desk needs the buy-side half of a holding rule. A target
		// price says "do not sell below this"; a ceiling says "do not bid
		// above this", which is the thing that stops the desk chasing a book
		// that has run away from the price you decided on.
		if err := d.ensureTableColumn("holding_rules", "max_bid_price", "REAL NOT NULL DEFAULT 0"); err != nil {
			return fmt.Errorf("migration v51 add holding_rules.max_bid_price: %w", err)
		}
		// And the manual override for lowball detection: a bid that is
		// parked on purpose even though it is not far enough under the book
		// for the automatic test to notice.
		if err := d.ensureTableColumn("holding_rules", "patient_bid", "INTEGER NOT NULL DEFAULT 0"); err != nil {
			return fmt.Errorf("migration v51 add holding_rules.patient_bid: %w", err)
		}
		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (51);`); err != nil {
			return fmt.Errorf("migration v51: %w", err)
		}
		logger.Info("DB", "Applied migration v51 (holding rules: bid ceiling + patient bid)")
	}

	if version < 52 {
		// FW Supply: campaigns, the lots that record what was actually spent,
		// and a regenerable plan.
		//
		// The same split as today_plan, for the same reason. fw_plan_cache is
		// disposable -- it can be rebuilt from zkill and a market fetch any
		// time. fw_campaign_lots cannot: it is the only source of the budget,
		// so a lost row is a lost record of ISK that left the wallet.
		//
		// Lots carry their own owner triple because the buyer is routinely not
		// the holder -- the Jita alt buys, an FW character or the corporation
		// holds and sells -- and their own dest_station_id, defaulted from the
		// campaign. That dest column is the one concession to the two-tier
		// idea: none of that logic is built, but grouping by dest from the
		// first row is what keeps adding it additive instead of a migration of
		// live lots.
		//
		// user_id is denormalized onto lots and the plan cache so every read
		// can be scoped by it directly. A campaign_id belonging to another user
		// then returns no rows, rather than relying on a join nobody forgets to
		// write.
		if _, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS fw_campaigns (
				campaign_id            INTEGER PRIMARY KEY AUTOINCREMENT,
				user_id                TEXT    NOT NULL,
				name                   TEXT    NOT NULL DEFAULT '',
				militia_faction_id     INTEGER NOT NULL DEFAULT 0,
				source_station_id      INTEGER NOT NULL DEFAULT 60003760,
				dest_station_id        INTEGER NOT NULL DEFAULT 0,
				budget_isk             REAL    NOT NULL DEFAULT 0,
				target_cover_days      REAL    NOT NULL DEFAULT 7,
				covered_multiple       REAL    NOT NULL DEFAULT 2,
				min_margin_pct         REAL    NOT NULL DEFAULT 10,
				freight_isk_per_m3     REAL    NOT NULL DEFAULT 0,
				step_over_days_cover   REAL    NOT NULL DEFAULT 0.5,
				category_ceilings_json TEXT    NOT NULL DEFAULT '',
				ship_profile           TEXT    NOT NULL DEFAULT '',
				max_trips              INTEGER NOT NULL DEFAULT 0,
				max_jumps_from_front   INTEGER NOT NULL DEFAULT 2,
				pinned_systems_json    TEXT    NOT NULL DEFAULT '',
				excluded_systems_json  TEXT    NOT NULL DEFAULT '',
				buyer_character_id     INTEGER NOT NULL DEFAULT 0,
				seller_owner_kind      TEXT    NOT NULL DEFAULT '',
				seller_owner_id        INTEGER NOT NULL DEFAULT 0,
				created_at             TEXT    NOT NULL DEFAULT '',
				updated_at             TEXT    NOT NULL DEFAULT ''
			);
			CREATE INDEX IF NOT EXISTS idx_fw_campaigns_user ON fw_campaigns(user_id);

			CREATE TABLE IF NOT EXISTS fw_campaign_lots (
				lot_id                   INTEGER PRIMARY KEY AUTOINCREMENT,
				campaign_id              INTEGER NOT NULL,
				user_id                  TEXT    NOT NULL,
				type_id                  INTEGER NOT NULL,
				type_name                TEXT    NOT NULL DEFAULT '',
				state                    TEXT    NOT NULL DEFAULT 'planned',
				qty                      INTEGER NOT NULL DEFAULT 0,
				qty_remaining            INTEGER NOT NULL DEFAULT 0,
				unit_cost_isk            REAL    NOT NULL DEFAULT 0,
				listed_price             REAL    NOT NULL DEFAULT 0,
				dest_station_id          INTEGER NOT NULL DEFAULT 0,
				acquired_by_character_id INTEGER NOT NULL DEFAULT 0,
				holder_owner_kind        TEXT    NOT NULL DEFAULT '',
				holder_owner_id          INTEGER NOT NULL DEFAULT 0,
				holder_name              TEXT    NOT NULL DEFAULT '',
				created_at               TEXT    NOT NULL DEFAULT '',
				updated_at               TEXT    NOT NULL DEFAULT ''
			);
			CREATE INDEX IF NOT EXISTS idx_fw_lots_campaign ON fw_campaign_lots(campaign_id, state);
			CREATE INDEX IF NOT EXISTS idx_fw_lots_user ON fw_campaign_lots(user_id);
			CREATE INDEX IF NOT EXISTS idx_fw_lots_type ON fw_campaign_lots(campaign_id, type_id);

			CREATE TABLE IF NOT EXISTS fw_plan_cache (
				campaign_id  INTEGER PRIMARY KEY,
				user_id      TEXT NOT NULL,
				generated_at TEXT NOT NULL,
				payload_json TEXT NOT NULL
			);

		`); err != nil {
			return fmt.Errorf("migration v52 fw campaigns: %w", err)
		}

		// demand_fitting_cache gains a scope key. Keyed (region_id, type_id) it
		// cannot express "Caldari militia, inside the warzone, over 7 days" --
		// two of those three facts have nowhere to live, and a militia profile
		// stored under a region ID would collide with the region's own.
		//
		// SQLite needs a table rebuild to change a primary key. This one is a
		// cache with no durable content, so the rebuild drops and recreates
		// without copying a single row: one refresh repopulates it. Copying
		// would mean inventing a scope for rows that never had one.
		if _, err := d.migrationExec(`
			DROP TABLE IF EXISTS demand_fitting_cache;
			CREATE TABLE demand_fitting_cache (
				scope_kind       TEXT    NOT NULL,
				scope_id         INTEGER NOT NULL,
				window_seconds   INTEGER NOT NULL,
				type_id          INTEGER NOT NULL,
				type_name        TEXT,
				category         TEXT    NOT NULL,
				total_destroyed  INTEGER NOT NULL DEFAULT 0,
				killmail_count   INTEGER NOT NULL DEFAULT 0,
				avg_per_killmail REAL    NOT NULL DEFAULT 0,
				est_daily_demand REAL    NOT NULL DEFAULT 0,
				sampled_kills    INTEGER NOT NULL DEFAULT 0,
				total_kills_24h  INTEGER NOT NULL DEFAULT 0,
				updated_at       TEXT    NOT NULL,
				PRIMARY KEY (scope_kind, scope_id, window_seconds, type_id)
			);
			CREATE INDEX IF NOT EXISTS idx_demand_fitting_scope
				ON demand_fitting_cache(scope_kind, scope_id, window_seconds);
			CREATE INDEX IF NOT EXISTS idx_demand_fitting_demand
				ON demand_fitting_cache(est_daily_demand DESC);
		`); err != nil {
			return fmt.Errorf("migration v52 rekey demand_fitting_cache: %w", err)
		}
		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (52)`); err != nil {
			return fmt.Errorf("migration v52 stamp: %w", err)
		}
		logger.Info("DB", "Applied migration v52 (FW campaigns + lots + plan cache; scope-keyed fitting demand cache)")
	}

	if version < 53 {
		// The second demand window.
		//
		// Seconds rather than a label, so moving 30 days to 45 is a settings
		// change and not a migration. Zero is off, which is both the default and
		// what every existing campaign means: seven days was the only window
		// there was, and a campaign that predates the choice has not made one.
		if err := d.ensureTableColumn("fw_campaigns", "long_demand_window_seconds", "INTEGER NOT NULL DEFAULT 0"); err != nil {
			return fmt.Errorf("migration v53 add fw_campaigns.long_demand_window_seconds: %w", err)
		}
		// Which of the two rates drives cover and quantities. The short window is
		// fixed at seven days -- zkillboard's pastSeconds ceiling, and what "this
		// week" means -- so 'short' is the answer that costs nothing to default
		// to and is what every campaign written before this column did.
		if err := d.ensureTableColumn("fw_campaigns", "size_against", "TEXT NOT NULL DEFAULT 'short'"); err != nil {
			return fmt.Errorf("migration v53 add fw_campaigns.size_against: %w", err)
		}
		// What a cached demand profile's fetch actually managed.
		//
		// demand_fitting_cache stores per-type rates and nothing else, which was
		// enough while every profile covered the window it asked for. A long
		// window does not: each calendar month is paged separately against its
		// own 100-page limit, so a quarter can come back with a hole in the
		// middle, and the rates are scaled to what was covered rather than to
		// what was requested.
		//
		// Without this, serving from cache would serve those rates with the
		// warnings stripped off -- numbers that look complete because the
		// sentence saying they are not was never stored. A fetch that came back
		// thin is a warning, never an absence, and that has to survive the cache
		// or the cache is where the warning goes to die.
		//
		// One row per scope rather than columns on the per-type table: these are
		// facts about the sample, not about a type, and repeating a warning list
		// across two thousand rows would store it two thousand times.
		if _, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS demand_scope_coverage (
				scope_kind       TEXT    NOT NULL,
				scope_id         INTEGER NOT NULL,
				window_seconds   INTEGER NOT NULL,
				fetched_kills    INTEGER NOT NULL DEFAULT 0,
				in_warzone_kills INTEGER NOT NULL DEFAULT 0,
				covered_seconds  REAL    NOT NULL DEFAULT 0,
				truncated        INTEGER NOT NULL DEFAULT 0,
				warnings_json    TEXT    NOT NULL DEFAULT '',
				months_json      TEXT    NOT NULL DEFAULT '',
				updated_at       TEXT    NOT NULL,
				PRIMARY KEY (scope_kind, scope_id, window_seconds)
			);
		`); err != nil {
			return fmt.Errorf("migration v53 demand scope coverage: %w", err)
		}
		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (53);`); err != nil {
			return fmt.Errorf("migration v53: %w", err)
		}
		logger.Info("DB", "Applied migration v53 (FW campaigns: long demand window + sizing window; demand scope coverage)")
	}

	if version < 54 {
		// Per-item overrides: your judgment beating the algorithm's, per type.
		// An included type always gets a price and a quantity when there is a
		// real cover gap, past the automatic caution that would otherwise drop
		// it; an excluded type never appears at all. Empty string, not "[]" or
		// "null", so a column read back by anything that does not parse JSON
		// still reads as empty -- the same convention pinned_systems_json and
		// excluded_systems_json already use.
		if err := d.ensureTableColumn("fw_campaigns", "included_types_json", "TEXT NOT NULL DEFAULT ''"); err != nil {
			return fmt.Errorf("migration v54 add fw_campaigns.included_types_json: %w", err)
		}
		if err := d.ensureTableColumn("fw_campaigns", "excluded_types_json", "TEXT NOT NULL DEFAULT ''"); err != nil {
			return fmt.Errorf("migration v54 add fw_campaigns.excluded_types_json: %w", err)
		}
		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (54);`); err != nil {
			return fmt.Errorf("migration v54: %w", err)
		}
		logger.Info("DB", "Applied migration v54 (FW campaigns: per-item ship-always / never-ship overrides)")
	}

	if version < 55 {
		// Scan presets, following your login the same way cockpit_loadouts
		// does -- a named opaque payload per user, with one active flag. Here
		// the "one" is per (user, tab): flipper and station each remember
		// their own active choice today via separate localStorage keys, so
		// the partial unique index needs tab in it, not just user_id like
		// cockpit_loadouts'.
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS saved_presets (
				user_id      TEXT NOT NULL,
				preset_id    TEXT NOT NULL,
				tab          TEXT NOT NULL,
				name         TEXT NOT NULL,
				payload_json TEXT NOT NULL,
				is_active    INTEGER NOT NULL DEFAULT 0,
				created_at   TEXT NOT NULL,
				updated_at   TEXT NOT NULL,
				PRIMARY KEY (user_id, preset_id)
			);
			CREATE UNIQUE INDEX IF NOT EXISTS idx_saved_presets_active
				ON saved_presets(user_id, tab)
				WHERE is_active = 1;

			INSERT OR IGNORE INTO schema_version (version) VALUES (55);
		`)
		if err != nil {
			return fmt.Errorf("migration v55: %w", err)
		}
		logger.Info("DB", "Applied migration v55 (saved scan presets)")
	}

	if version < 56 {
		// PI Factory's portfolio: one row per planned factory line. Ordering
		// carried explicitly (sort_order) since a plain table has no order of
		// its own, and there is exactly one implicit portfolio per user here
		// -- not several named ones like stockpiles -- so no header table.
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS pi_factory_entries (
				user_id       TEXT NOT NULL,
				client_id     TEXT NOT NULL,
				name          TEXT NOT NULL,
				schematic_id  INTEGER NOT NULL,
				factory_count INTEGER NOT NULL,
				sort_order    INTEGER NOT NULL,
				PRIMARY KEY (user_id, client_id)
			);
			CREATE INDEX IF NOT EXISTS idx_pi_factory_entries_user
				ON pi_factory_entries(user_id, sort_order);

			INSERT OR IGNORE INTO schema_version (version) VALUES (56);
		`)
		if err != nil {
			return fmt.Errorf("migration v56: %w", err)
		}
		logger.Info("DB", "Applied migration v56 (PI Factory portfolio)")
	}

	if version < 57 {
		// LP Store: the user's own price per run for selling a blueprint copy,
		// replacing the contract-based estimate for that type. Keyed by type,
		// not offer: two offers for the same blueprint sell the same copy.
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS lp_bpc_price_overrides (
				user_id       TEXT NOT NULL,
				type_id       INTEGER NOT NULL,
				price_per_run REAL NOT NULL,
				updated_at    TEXT NOT NULL,
				PRIMARY KEY (user_id, type_id)
			);

			INSERT OR IGNORE INTO schema_version (version) VALUES (57);
		`)
		if err != nil {
			return fmt.Errorf("migration v57: %w", err)
		}
		logger.Info("DB", "Applied migration v57 (LP store blueprint price overrides)")
	}

	if version < 58 {
		// ISK/h sessions: the wallet balance and item counts recorded when a
		// session starts, so income can be measured against them later. The
		// baseline and final summary are private (wallet and inventory).
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS income_sessions (
				id               INTEGER PRIMARY KEY AUTOINCREMENT,
				user_id          TEXT NOT NULL,
				scope            TEXT NOT NULL,
				character_ids    TEXT NOT NULL,
				started_at       TEXT NOT NULL,
				ended_at         TEXT NOT NULL DEFAULT '',
				baseline_private TEXT NOT NULL DEFAULT '',
				summary_private  TEXT NOT NULL DEFAULT ''
			);
			CREATE INDEX IF NOT EXISTS idx_income_sessions_user
				ON income_sessions(user_id, started_at);

			INSERT OR IGNORE INTO schema_version (version) VALUES (58);
		`)
		if err != nil {
			return fmt.Errorf("migration v58: %w", err)
		}
		logger.Info("DB", "Applied migration v58 (ISK/h sessions)")
	}

	if version < 59 {
		// Net worth: one snapshot per user per UTC day (the latest computation
		// of that day wins) for the Home trend line, plus which corporations
		// the user leaves out of the total. The total is a numeric aggregate
		// and stays queryable; the per-holder detail is private.
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS networth_snapshots (
				user_id        TEXT NOT NULL,
				snapshot_date  TEXT NOT NULL,
				total_isk      REAL NOT NULL,
				detail_private TEXT NOT NULL DEFAULT '',
				updated_at     TEXT NOT NULL,
				PRIMARY KEY (user_id, snapshot_date)
			);
			CREATE TABLE IF NOT EXISTS networth_settings (
				user_id                  TEXT PRIMARY KEY,
				excluded_corporation_ids TEXT NOT NULL DEFAULT '[]'
			);

			INSERT OR IGNORE INTO schema_version (version) VALUES (59);
		`)
		if err != nil {
			return fmt.Errorf("migration v59: %w", err)
		}
		logger.Info("DB", "Applied migration v59 (net worth snapshots)")
	}

	if version < 60 {
		// Character groups: named sets of the user's characters (for example
		// "Main trio"), stored as one JSON list per user.
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS character_groups (
				user_id     TEXT PRIMARY KEY,
				groups_json TEXT NOT NULL DEFAULT '[]'
			);

			INSERT OR IGNORE INTO schema_version (version) VALUES (60);
		`)
		if err != nil {
			return fmt.Errorf("migration v60: %w", err)
		}
		logger.Info("DB", "Applied migration v60 (character groups)")
	}

	if version < 61 {
		// Personal access tokens: let a local agent (Claude Code over MCP)
		// read this user's data without the browser's session cookie. Only
		// a SHA-256 of the token is stored; the token itself is shown once.
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS access_tokens (
				id           TEXT PRIMARY KEY,
				user_id      TEXT NOT NULL,
				name         TEXT NOT NULL DEFAULT '',
				token_hash   TEXT NOT NULL UNIQUE,
				prefix       TEXT NOT NULL DEFAULT '',
				created_at   TEXT NOT NULL,
				last_used_at TEXT NOT NULL DEFAULT ''
			);
			CREATE INDEX IF NOT EXISTS idx_access_tokens_user ON access_tokens(user_id);

			INSERT OR IGNORE INTO schema_version (version) VALUES (61);
		`)
		if err != nil {
			return fmt.Errorf("migration v61: %w", err)
		}
		logger.Info("DB", "Applied migration v61 (access tokens)")
	}

	if version < 62 {
		// Corporation LP entered by hand. ESI has no corporation loyalty
		// endpoint, so the only record of a player corp's LP wallet is what
		// the user types. One row per (player corp, LP store corporation);
		// names are kept so the row reads correctly without an ESI lookup.
		_, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS lp_corp_manual (
				user_id               TEXT    NOT NULL,
				holder_corporation_id INTEGER NOT NULL,
				holder_name           TEXT    NOT NULL DEFAULT '',
				corporation_id        INTEGER NOT NULL,
				corporation_name      TEXT    NOT NULL DEFAULT '',
				loyalty_points        INTEGER NOT NULL,
				updated_at            TEXT    NOT NULL,
				PRIMARY KEY (user_id, holder_corporation_id, corporation_id)
			);

			INSERT OR IGNORE INTO schema_version (version) VALUES (62);
		`)
		if err != nil {
			return fmt.Errorf("migration v62: %w", err)
		}
		logger.Info("DB", "Applied migration v62 (manual corp LP)")
	}

	if version < 63 {
		// The retention sweeps delete by date alone, and none of these columns
		// led an index, so every sweep scanned the whole table while holding
		// the only connection.
		// A database that came up through old migrations may lack a table;
		// index only the ones that are there.
		for _, ix := range []struct{ table, stmt string }{
			{"market_history", `CREATE INDEX IF NOT EXISTS idx_market_history_date ON market_history(date)`},
			{"market_history_meta", `CREATE INDEX IF NOT EXISTS idx_market_history_meta_updated ON market_history_meta(updated_at)`},
			{"orderbook_snapshots", `CREATE INDEX IF NOT EXISTS idx_orderbook_snapshots_captured ON orderbook_snapshots(captured_at)`},
		} {
			var n int
			if err := d.sql.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, ix.table).Scan(&n); err != nil {
				return fmt.Errorf("migration v63: %w", err)
			}
			if n == 0 {
				continue
			}
			if _, err := d.migrationExec(ix.stmt); err != nil {
				return fmt.Errorf("migration v63: %w", err)
			}
		}
		if _, err := d.migrationExec(`INSERT OR IGNORE INTO schema_version (version) VALUES (63)`); err != nil {
			return fmt.Errorf("migration v63: %w", err)
		}
		logger.Info("DB", "Applied migration v63 (retention indexes)")
	}

	if version < 64 {
		// AI provider API keys, kept here (sealed by the privacy codec)
		// instead of in browser localStorage, where any script in the page
		// could read them.
		if _, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS ai_provider_keys (
				user_id    TEXT NOT NULL,
				provider   TEXT NOT NULL,
				api_key    TEXT NOT NULL,
				updated_at TEXT NOT NULL,
				PRIMARY KEY (user_id, provider)
			);
			INSERT OR IGNORE INTO schema_version (version) VALUES (64);
		`); err != nil {
			return fmt.Errorf("migration v64: %w", err)
		}
		logger.Info("DB", "Applied migration v64 (AI provider keys)")
	}

	if version < 65 {
		// Last run of each "what should I do?" sweep (build batches, hauling
		// routes, news), so a screen and the advisor read the same result.
		if _, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS advisor_runs (
				user_id      TEXT NOT NULL,
				kind         TEXT NOT NULL,
				generated_at TEXT NOT NULL,
				payload_json TEXT NOT NULL,
				PRIMARY KEY (user_id, kind)
			);
			INSERT OR IGNORE INTO schema_version (version) VALUES (65);
		`); err != nil {
			return fmt.Errorf("migration v65: %w", err)
		}
		logger.Info("DB", "Applied migration v65 (advisor runs)")
	}

	if version < 66 {
		// Buy prices typed in for past sales that have no purchase on record,
		// and the last failure of each wallet sync, so the Ledger can say why
		// a wallet is behind instead of only that it is.
		if _, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS journal_sale_costs (
				user_id     TEXT NOT NULL,
				sell_txn_id INTEGER NOT NULL,
				type_id     INTEGER NOT NULL,
				unit_cost   REAL NOT NULL,
				updated_at  TEXT NOT NULL,
				PRIMARY KEY (user_id, sell_txn_id)
			);
			CREATE TABLE IF NOT EXISTS wallet_sync_errors (
				user_id      TEXT NOT NULL,
				wallet_key   TEXT NOT NULL,
				kind         TEXT NOT NULL,
				error        TEXT NOT NULL,
				attempted_at TEXT NOT NULL,
				PRIMARY KEY (user_id, wallet_key, kind)
			);
			INSERT OR IGNORE INTO schema_version (version) VALUES (66);
		`); err != nil {
			return fmt.Errorf("migration v66: %w", err)
		}
		logger.Info("DB", "Applied migration v66 (sale buy prices + sync errors)")
	}

	if version < 67 {
		// The hand-reset extractor timer for characters not logged in here.
		if _, err := d.migrationExec(`
			CREATE TABLE IF NOT EXISTS pi_alpha_timer (
				user_id  TEXT PRIMARY KEY,
				reset_at TEXT NOT NULL
			);
			INSERT OR IGNORE INTO schema_version (version) VALUES (67);
		`); err != nil {
			return fmt.Errorf("migration v67: %w", err)
		}
		logger.Info("DB", "Applied migration v67 (PI alpha timer)")
	}

	// Unnumbered on purpose — see industry_tracking.go.
	if err := d.ensureIndustryTrackingSchema(); err != nil {
		return err
	}

	return nil
}

func (d *DB) tableExists(tableName string) (bool, error) {
	var name string
	err := d.sql.QueryRow(
		`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ? LIMIT 1`,
		tableName,
	).Scan(&name)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (d *DB) ensureTableColumn(tableName, columnName, columnDef string) error {
	rows, err := d.sql.Query("PRAGMA table_info(" + tableName + ")")
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var cid int
		var name, typ string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			return err
		}
		if strings.EqualFold(name, columnName) {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}

	_, err = d.sql.Exec("ALTER TABLE " + tableName + " ADD COLUMN " + columnName + " " + columnDef)
	return err
}

// SqlDB returns the underlying *sql.DB for use by other packages (e.g. auth store).
func (d *DB) SqlDB() *sql.DB {
	return d.sql
}

// SetPrivacyCodec attaches optional field-level encryption for user-scoped
// private text fields. Numeric analytics stay queryable in SQLite.
func (d *DB) SetPrivacyCodec(codec PrivacyCodec) {
	if d == nil {
		return
	}
	d.privacy = codec
}
