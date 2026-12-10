package db

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Automatic step tracking from EVE industry jobs.
//
// Three pieces of state:
//   - industry_esi_jobs: every job ESI has shown us for the user's characters
//     (and their corp's jobs they installed), refreshed on each sync. Unlike
//     industry_jobs_archive it keeps active jobs too — they are the point.
//   - industry_task_job_links: which EVE job counts toward which step. Rows
//     with source "auto" are rebuilt by the matcher on every sync; "manual"
//     rows are the user's corrections and the matcher never touches them.
//     A manual row with task_id 0 means "this job belongs to no step".
//   - industry_tasks.tracking: "auto" lets the matcher set the step's status;
//     "manual" (set whenever the user changes the status by hand) freezes it.
//
// The schema is created idempotently rather than as a numbered migration:
// this fork rebases on an upstream that also adds migrations, and a shared
// version number would make one side's migration silently never run.

const (
	IndustryTrackingAuto   = "auto"
	IndustryTrackingManual = "manual"

	IndustryLinkSourceAuto   = "auto"
	IndustryLinkSourceManual = "manual"
)

func (d *DB) ensureIndustryTrackingSchema() error {
	if _, err := d.sql.Exec(`
		CREATE TABLE IF NOT EXISTS industry_esi_jobs (
			user_id           TEXT NOT NULL,
			job_id            INTEGER NOT NULL,
			character_id      INTEGER NOT NULL DEFAULT 0,
			corporation_id    INTEGER NOT NULL DEFAULT 0,
			activity_id       INTEGER NOT NULL DEFAULT 0,
			blueprint_type_id INTEGER NOT NULL DEFAULT 0,
			product_type_id   INTEGER NOT NULL DEFAULT 0,
			runs              INTEGER NOT NULL DEFAULT 0,
			successful_runs   INTEGER NOT NULL DEFAULT 0,
			status            TEXT NOT NULL DEFAULT '',
			facility_id       INTEGER NOT NULL DEFAULT 0,
			start_date        TEXT NOT NULL DEFAULT '',
			end_date          TEXT NOT NULL DEFAULT '',
			completed_date    TEXT NOT NULL DEFAULT '',
			updated_at        TEXT NOT NULL,
			PRIMARY KEY (user_id, job_id)
		);
		CREATE INDEX IF NOT EXISTS idx_industry_esi_jobs_user_start
			ON industry_esi_jobs(user_id, start_date DESC);

		CREATE TABLE IF NOT EXISTS industry_task_job_links (
			user_id    TEXT NOT NULL,
			job_id     INTEGER NOT NULL,
			task_id    INTEGER NOT NULL DEFAULT 0,
			source     TEXT NOT NULL DEFAULT 'auto',
			created_at TEXT NOT NULL,
			PRIMARY KEY (user_id, job_id)
		);
		CREATE INDEX IF NOT EXISTS idx_industry_task_job_links_task
			ON industry_task_job_links(user_id, task_id);

		CREATE TABLE IF NOT EXISTS industry_tracking_sync (
			user_id   TEXT PRIMARY KEY,
			synced_at TEXT NOT NULL DEFAULT '',
			errors    TEXT NOT NULL DEFAULT ''
		);
	`); err != nil {
		return fmt.Errorf("industry tracking schema: %w", err)
	}
	had, err := d.tableHasColumn("industry_tasks", "tracking")
	if err != nil {
		return err
	}
	if err := d.ensureTableColumn("industry_tasks", "tracking", "TEXT NOT NULL DEFAULT 'auto'"); err != nil {
		return err
	}
	if !had {
		// Steps already moved past "planned" were moved by hand, before
		// tracking existed. Keep them as the user left them.
		if _, err := d.sql.Exec(`
			UPDATE industry_tasks SET tracking = 'manual'
			 WHERE status IN ('active', 'paused', 'completed', 'cancelled')
		`); err != nil {
			return fmt.Errorf("industry tracking backfill: %w", err)
		}
	}
	return nil
}

func (d *DB) tableHasColumn(table, column string) (bool, error) {
	rows, err := d.sql.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			cid       int
			name, typ string
			notNull   int
			dflt      sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			return false, err
		}
		if strings.EqualFold(name, column) {
			return true, nil
		}
	}
	return false, rows.Err()
}

// IndustryESIJob is one EVE industry job as ESI reported it.
type IndustryESIJob struct {
	JobID           int64  `json:"job_id"`
	CharacterID     int64  `json:"character_id"`
	CorporationID   int64  `json:"corporation_id"`
	ActivityID      int32  `json:"activity_id"`
	BlueprintTypeID int32  `json:"blueprint_type_id"`
	ProductTypeID   int32  `json:"product_type_id"`
	Runs            int32  `json:"runs"`
	SuccessfulRuns  int32  `json:"successful_runs"`
	Status          string `json:"status"`
	FacilityID      int64  `json:"facility_id"`
	StartDate       string `json:"start_date"`
	EndDate         string `json:"end_date"`
	CompletedDate   string `json:"completed_date"`
}

// IndustryTaskJobLink ties one EVE job to a step (TaskID 0 = to no step).
type IndustryTaskJobLink struct {
	JobID  int64  `json:"job_id"`
	TaskID int64  `json:"task_id"`
	Source string `json:"source"`
}

// IndustryTrackingTask is the slice of a step the matcher needs.
type IndustryTrackingTask struct {
	TaskID           int64
	ProjectID        int64
	ProjectStatus    string
	ProjectCreatedAt string
	Activity         string
	ProductTypeID    int32
	TargetRuns       int32
	Status           string
	Tracking         string
}

// UpsertIndustryESIJobsForUser stores the jobs ESI returned. Existing rows
// are updated in place: a job's status and dates change as it runs.
func (d *DB) UpsertIndustryESIJobsForUser(userID string, jobs []IndustryESIJob) error {
	userID = normalizeUserID(userID)
	if len(jobs) == 0 {
		return nil
	}
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`
		INSERT INTO industry_esi_jobs (
			user_id, job_id, character_id, corporation_id, activity_id,
			blueprint_type_id, product_type_id, runs, successful_runs, status,
			facility_id, start_date, end_date, completed_date, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id, job_id) DO UPDATE SET
			character_id      = CASE WHEN excluded.character_id > 0 THEN excluded.character_id ELSE industry_esi_jobs.character_id END,
			corporation_id    = CASE WHEN excluded.corporation_id > 0 THEN excluded.corporation_id ELSE industry_esi_jobs.corporation_id END,
			activity_id       = excluded.activity_id,
			blueprint_type_id = excluded.blueprint_type_id,
			product_type_id   = excluded.product_type_id,
			runs              = excluded.runs,
			successful_runs   = excluded.successful_runs,
			status            = excluded.status,
			facility_id       = excluded.facility_id,
			start_date        = excluded.start_date,
			end_date          = excluded.end_date,
			completed_date    = excluded.completed_date,
			updated_at        = excluded.updated_at
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	now := time.Now().UTC().Format(time.RFC3339)
	for _, j := range jobs {
		if j.JobID <= 0 {
			continue
		}
		if _, err := stmt.Exec(
			userID, j.JobID, j.CharacterID, j.CorporationID, j.ActivityID,
			j.BlueprintTypeID, j.ProductTypeID, j.Runs, j.SuccessfulRuns, j.Status,
			j.FacilityID, j.StartDate, j.EndDate, j.CompletedDate, now,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListIndustryESIJobsForUser returns stored jobs started at or after since
// (RFC3339; empty = all), newest first.
func (d *DB) ListIndustryESIJobsForUser(userID, since string) ([]IndustryESIJob, error) {
	userID = normalizeUserID(userID)
	rows, err := d.sql.Query(`
		SELECT job_id, character_id, corporation_id, activity_id, blueprint_type_id,
		       product_type_id, runs, successful_runs, status, facility_id,
		       start_date, end_date, completed_date
		  FROM industry_esi_jobs
		 WHERE user_id = ? AND (? = '' OR start_date >= ?)
		 ORDER BY start_date DESC, job_id DESC
	`, userID, since, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IndustryESIJob{}
	for rows.Next() {
		var j IndustryESIJob
		if err := rows.Scan(&j.JobID, &j.CharacterID, &j.CorporationID, &j.ActivityID, &j.BlueprintTypeID,
			&j.ProductTypeID, &j.Runs, &j.SuccessfulRuns, &j.Status, &j.FacilityID,
			&j.StartDate, &j.EndDate, &j.CompletedDate); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// ListIndustryTaskJobLinksForUser returns every link, auto and manual.
func (d *DB) ListIndustryTaskJobLinksForUser(userID string) ([]IndustryTaskJobLink, error) {
	userID = normalizeUserID(userID)
	rows, err := d.sql.Query(`
		SELECT job_id, task_id, source FROM industry_task_job_links WHERE user_id = ?
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IndustryTaskJobLink{}
	for rows.Next() {
		var l IndustryTaskJobLink
		if err := rows.Scan(&l.JobID, &l.TaskID, &l.Source); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ListIndustryTrackingTasksForUser returns every step the user has, with
// its batch's status and creation time.
func (d *DB) ListIndustryTrackingTasksForUser(userID string) ([]IndustryTrackingTask, error) {
	userID = normalizeUserID(userID)
	rows, err := d.sql.Query(`
		SELECT t.id, t.project_id, p.status, p.created_at, t.activity, t.product_type_id,
		       t.target_runs, t.status, t.tracking
		  FROM industry_tasks t
		  JOIN industry_projects p ON p.id = t.project_id AND p.user_id = t.user_id
		 WHERE t.user_id = ?
		 ORDER BY p.created_at ASC, p.id ASC, t.id ASC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IndustryTrackingTask{}
	for rows.Next() {
		var t IndustryTrackingTask
		if err := rows.Scan(&t.TaskID, &t.ProjectID, &t.ProjectStatus, &t.ProjectCreatedAt, &t.Activity,
			&t.ProductTypeID, &t.TargetRuns, &t.Status, &t.Tracking); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ApplyIndustryTrackingForUser swaps in a fresh set of auto links and the
// statuses the matcher derived, in one transaction. Manual links are left
// alone. Status updates only land on steps still in auto mode, re-checked
// inside the transaction so a hand edit made mid-sync wins.
func (d *DB) ApplyIndustryTrackingForUser(userID string, autoLinks []IndustryTaskJobLink, statuses map[int64]string) error {
	userID = normalizeUserID(userID)
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM industry_task_job_links WHERE user_id = ? AND source = 'auto'`, userID); err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, l := range autoLinks {
		if _, err := tx.Exec(`
			INSERT INTO industry_task_job_links (user_id, job_id, task_id, source, created_at)
			VALUES (?, ?, ?, 'auto', ?)
			ON CONFLICT(user_id, job_id) DO NOTHING
		`, userID, l.JobID, l.TaskID, now); err != nil {
			return err
		}
	}
	for taskID, status := range statuses {
		if normalizeIndustryTaskStatus(status) == "" {
			continue
		}
		if _, err := tx.Exec(`
			UPDATE industry_tasks SET status = ?, updated_at = ?
			 WHERE user_id = ? AND id = ? AND tracking = 'auto' AND status <> ?
		`, status, now, userID, taskID, status); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SetIndustryTaskJobLinkForUser records the user's correction for one job:
// taskID > 0 pins it to that step, 0 says it belongs to no step. The step
// must be the user's own.
func (d *DB) SetIndustryTaskJobLinkForUser(userID string, jobID, taskID int64) error {
	userID = normalizeUserID(userID)
	if jobID <= 0 {
		return fmt.Errorf("job_id must be positive")
	}
	if taskID > 0 {
		var one int
		err := d.sql.QueryRow(`SELECT 1 FROM industry_tasks WHERE user_id = ? AND id = ?`, userID, taskID).Scan(&one)
		if err == sql.ErrNoRows {
			return sql.ErrNoRows
		}
		if err != nil {
			return err
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := d.sql.Exec(`
		INSERT INTO industry_task_job_links (user_id, job_id, task_id, source, created_at)
		VALUES (?, ?, ?, 'manual', ?)
		ON CONFLICT(user_id, job_id) DO UPDATE SET task_id = excluded.task_id, source = 'manual', created_at = excluded.created_at
	`, userID, jobID, taskID, now)
	return err
}

// ClearIndustryTaskJobLinkForUser drops the user's correction for a job so
// the matcher decides again.
func (d *DB) ClearIndustryTaskJobLinkForUser(userID string, jobID int64) error {
	userID = normalizeUserID(userID)
	_, err := d.sql.Exec(`DELETE FROM industry_task_job_links WHERE user_id = ? AND job_id = ? AND source = 'manual'`, userID, jobID)
	return err
}

// SetIndustryTaskTrackingForUser switches steps between auto and manual.
func (d *DB) SetIndustryTaskTrackingForUser(userID string, taskIDs []int64, mode string) error {
	userID = normalizeUserID(userID)
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != IndustryTrackingAuto && mode != IndustryTrackingManual {
		return fmt.Errorf("invalid tracking mode")
	}
	for _, id := range taskIDs {
		if _, err := d.sql.Exec(`UPDATE industry_tasks SET tracking = ? WHERE user_id = ? AND id = ?`, mode, userID, id); err != nil {
			return err
		}
	}
	return nil
}

// IndustryTaskTrackingModesForUser maps task id → tracking mode.
func (d *DB) IndustryTaskTrackingModesForUser(userID string, projectID int64) (map[int64]string, error) {
	userID = normalizeUserID(userID)
	rows, err := d.sql.Query(`SELECT id, tracking FROM industry_tasks WHERE user_id = ? AND project_id = ?`, userID, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var mode string
		if err := rows.Scan(&id, &mode); err != nil {
			return nil, err
		}
		out[id] = mode
	}
	return out, rows.Err()
}

// IndustryTrackingSyncState is when ESI jobs were last pulled, and what failed.
type IndustryTrackingSyncState struct {
	SyncedAt string `json:"synced_at"`
	Errors   string `json:"errors"`
}

func (d *DB) GetIndustryTrackingSyncForUser(userID string) (IndustryTrackingSyncState, error) {
	userID = normalizeUserID(userID)
	var s IndustryTrackingSyncState
	err := d.sql.QueryRow(`SELECT synced_at, errors FROM industry_tracking_sync WHERE user_id = ?`, userID).Scan(&s.SyncedAt, &s.Errors)
	if err == sql.ErrNoRows {
		return s, nil
	}
	return s, err
}

func (d *DB) SetIndustryTrackingSyncForUser(userID string, state IndustryTrackingSyncState) error {
	userID = normalizeUserID(userID)
	_, err := d.sql.Exec(`
		INSERT INTO industry_tracking_sync (user_id, synced_at, errors) VALUES (?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET synced_at = excluded.synced_at, errors = excluded.errors
	`, userID, state.SyncedAt, state.Errors)
	return err
}
