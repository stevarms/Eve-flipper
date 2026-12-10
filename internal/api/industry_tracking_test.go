package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"eve-flipper/internal/db"
)

// End to end through the handlers: auto-match, then every manual fix the
// UI offers — link a missed job, "not this step", undo, a hand-set status,
// and turning tracking back on.
func TestIndustryTrackingManualFixesEndToEnd(t *testing.T) {
	database := openAPITestDB(t)
	const userID = "user-tracking"
	srv := newAuthedIndustryTestServer(t, database, userID)

	project, err := database.CreateIndustryProjectForUser(userID, db.IndustryProjectCreateInput{Name: "navy", Status: db.IndustryProjectStatusPlanned})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.ApplyIndustryPlanForUser(userID, project.ID, db.IndustryPlanPatch{
		Replace: true,
		Tasks: []db.IndustryTaskPlanInput{
			{Name: "manufacturing Jackdaw", Activity: "manufacturing", ProductTypeID: 34828, TargetRuns: 18},
			{Name: "manufacturing Raven Navy Issue", Activity: "manufacturing", ProductTypeID: 17636, TargetRuns: 3},
		},
	}); err != nil {
		t.Fatal(err)
	}
	tasks, _ := database.ListIndustryTrackingTasksForUser(userID)
	jackdaw, raven := tasks[0].TaskID, tasks[1].TaskID

	start := time.Now().UTC().Add(time.Minute).Format(time.RFC3339)
	end := time.Now().UTC().Add(5 * time.Hour).Format(time.RFC3339)
	if err := database.UpsertIndustryESIJobsForUser(userID, []db.IndustryESIJob{
		{JobID: 100, CharacterID: 90000001, ActivityID: 1, ProductTypeID: 34828, Runs: 10, Status: "active", StartDate: start, EndDate: end},
		{JobID: 101, CharacterID: 90000001, ActivityID: 1, ProductTypeID: 34828, Runs: 8, Status: "delivered", StartDate: start},
		{JobID: 102, CharacterID: 90000001, ActivityID: 1, ProductTypeID: 17636, Runs: 3, Status: "active", StartDate: start, EndDate: end},
		// Built under a different product id than planned — the matcher
		// can't know; the user links it by hand.
		{JobID: 103, CharacterID: 90000001, ActivityID: 1, ProductTypeID: 999, Runs: 1, Status: "active", StartDate: start, EndDate: end},
	}); err != nil {
		t.Fatal(err)
	}

	post := func(path string, body any) {
		t.Helper()
		raw, _ := json.Marshal(body)
		rec := httptest.NewRecorder()
		req := requestWithUserID(http.MethodPost, path, bytes.NewReader(raw), userID)
		switch path {
		case "/api/auth/industry/tracking/link":
			srv.handleAuthIndustryTrackingLink(rec, req)
		case "/api/auth/industry/tracking/reset":
			srv.handleAuthIndustryTrackingReset(rec, req)
		case "/api/auth/industry/tracking/mode":
			srv.handleAuthIndustryTrackingMode(rec, req)
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	type view struct {
		Tasks []struct {
			TaskID     int64  `json:"task_id"`
			Tracking   string `json:"tracking"`
			LinkedRuns int64  `json:"linked_runs"`
			Running    int    `json:"running"`
			Jobs       []struct {
				JobID  int64  `json:"job_id"`
				Source string `json:"source"`
			} `json:"jobs"`
		} `json:"tasks"`
		Unmatched []struct {
			JobID   int64 `json:"job_id"`
			Ignored bool  `json:"ignored"`
		} `json:"unmatched"`
	}
	get := func() (view, map[int64]string) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := requestWithUserID(http.MethodGet, "/api/auth/industry/projects/x/tracking", nil, userID)
		req.SetPathValue("projectID", jsonInt(project.ID))
		srv.handleAuthIndustryProjectTracking(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("tracking GET: %d %s", rec.Code, rec.Body.String())
		}
		var v view
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		statuses := map[int64]string{}
		all, _ := database.ListIndustryTrackingTasksForUser(userID)
		for _, tk := range all {
			statuses[tk.TaskID] = tk.Status
		}
		return v, statuses
	}
	taskView := func(v view, id int64) (runs int64, mode string, jobs map[int64]string) {
		jobs = map[int64]string{}
		for _, tk := range v.Tasks {
			if tk.TaskID == id {
				for _, j := range tk.Jobs {
					jobs[j.JobID] = j.Source
				}
				return tk.LinkedRuns, tk.Tracking, jobs
			}
		}
		return 0, "", jobs
	}

	// 1. Auto: Jackdaw gets 10+8, the Raven its job; 103 is left over.
	if err := srv.rematchIndustryTracking(userID); err != nil {
		t.Fatal(err)
	}
	v, st := get()
	if runs, mode, _ := taskView(v, jackdaw); runs != 18 || mode != "auto" || st[jackdaw] != db.IndustryTaskStatusActive {
		t.Fatalf("jackdaw: runs=%d mode=%s status=%s", runs, mode, st[jackdaw])
	}
	if len(v.Unmatched) != 1 || v.Unmatched[0].JobID != 103 {
		t.Fatalf("job 103 should be offered as unmatched: %+v", v.Unmatched)
	}

	// 2. Link the missed job to the Raven by hand.
	post("/api/auth/industry/tracking/link", map[string]int64{"job_id": 103, "task_id": raven})
	v, _ = get()
	if _, _, jobs := taskView(v, raven); jobs[103] != "manual" || jobs[102] != "auto" {
		t.Fatalf("raven jobs after link: %v", jobs)
	}

	// 3. "Not this step" on the Raven's auto job: it leaves, shown as ignored.
	post("/api/auth/industry/tracking/link", map[string]int64{"job_id": 102, "task_id": 0})
	v, _ = get()
	if _, _, jobs := taskView(v, raven); len(jobs) != 1 || jobs[103] != "manual" {
		t.Fatalf("raven after ignoring 102: %v", jobs)
	}
	found := false
	for _, u := range v.Unmatched {
		if u.JobID == 102 && u.Ignored {
			found = true
		}
	}
	if !found {
		t.Fatalf("ignored job should be listed as ignored: %+v", v.Unmatched)
	}

	// 4. Undo: 102 is matched automatically again.
	post("/api/auth/industry/tracking/reset", map[string]int64{"job_id": 102})
	v, _ = get()
	if _, _, jobs := taskView(v, raven); jobs[102] != "auto" {
		t.Fatalf("102 should be back on the Raven automatically: %v", jobs)
	}

	// 5. A hand-set status sticks through a sync…
	if _, err := database.UpdateIndustryTaskStatusForUser(userID, raven, db.IndustryTaskStatusCompleted, nil); err != nil {
		t.Fatal(err)
	}
	if err := srv.rematchIndustryTracking(userID); err != nil {
		t.Fatal(err)
	}
	v, st = get()
	if _, mode, _ := taskView(v, raven); mode != "manual" || st[raven] != db.IndustryTaskStatusCompleted {
		t.Fatalf("hand-set Raven: mode=%s status=%s", mode, st[raven])
	}

	// 6. …until tracking is turned back on: jobs still running → active.
	post("/api/auth/industry/tracking/mode", map[string]any{"task_ids": []int64{raven}, "mode": "auto"})
	v, st = get()
	if _, mode, _ := taskView(v, raven); mode != "auto" || st[raven] != db.IndustryTaskStatusActive {
		t.Fatalf("after resuming: mode=%s status=%s", mode, st[raven])
	}

	// Another user's step can't be linked to.
	rec := httptest.NewRecorder()
	raw, _ := json.Marshal(map[string]int64{"job_id": 100, "task_id": raven})
	other := newAuthedIndustryTestServer(t, database, "user-other")
	other.handleAuthIndustryTrackingLink(rec, requestWithUserID(http.MethodPost, "/", bytes.NewReader(raw), "user-other"))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("linking to someone else's step: want 404, got %d", rec.Code)
	}
}

func jsonInt(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
