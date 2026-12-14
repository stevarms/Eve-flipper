package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"eve-flipper/internal/db"
	"eve-flipper/internal/esi"
)

// Automatic step tracking: pull the user's EVE industry jobs, decide which
// steps they belong to (matchIndustryTracking), and set step statuses.
// The user can pin a job to a step, mark it as no step's, or freeze a
// step's status by setting it by hand. See internal/db/industry_tracking.go.

// trackingSyncMinInterval keeps page loads from hammering ESI. ESI itself
// caches character industry jobs for 5 minutes, so syncing faster than
// that only re-reads the same data.
const trackingSyncMinInterval = 2 * time.Minute

var trackingSyncLocks sync.Map // userID → *sync.Mutex

func trackingSyncLock(userID string) *sync.Mutex {
	v, _ := trackingSyncLocks.LoadOrStore(userID, &sync.Mutex{})
	return v.(*sync.Mutex)
}

func esiJobToTracked(j esi.CharacterIndustryJob, characterID, corporationID int64) db.IndustryESIJob {
	return db.IndustryESIJob{
		JobID:           j.JobID,
		CharacterID:     characterID,
		CorporationID:   corporationID,
		ActivityID:      j.ActivityID,
		BlueprintTypeID: j.BlueprintTypeID,
		ProductTypeID:   j.ProductTypeID,
		Runs:            j.Runs,
		SuccessfulRuns:  j.SuccessfulRuns,
		Status:          j.Status,
		FacilityID:      j.FacilityID,
		StartDate:       j.StartDate,
		EndDate:         j.EndDate,
		CompletedDate:   j.CompletedDate,
	}
}

// fetchTrackedIndustryJobs pulls jobs for every character on the account,
// plus corp jobs those characters installed (jobs using corp blueprints are
// listed under the corporation). Per-source failures are collected, not
// fatal: one character with an expired token shouldn't stop the rest.
func (s *Server) fetchTrackedIndustryJobs(userID string) ([]db.IndustryESIJob, []string) {
	var errs []string
	sessions := s.sessions.ListForUser(userID)
	mine := map[int64]bool{}
	for _, sess := range sessions {
		mine[sess.CharacterID] = true
	}
	byID := map[int64]db.IndustryESIJob{}
	corpTokens := map[int32]string{} // corp → a token from one of its members
	corpOrder := []int32{}
	for _, sess := range sessions {
		token, err := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: token: %v", sess.CharacterName, err))
			continue
		}
		jobs, err := s.esi.GetCharacterIndustryJobs(sess.CharacterID, token, true)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", sess.CharacterName, err))
		} else {
			for _, j := range jobs {
				byID[j.JobID] = esiJobToTracked(j, sess.CharacterID, 0)
			}
		}
		if corpID, err := s.esi.GetCharacterCorporationID(sess.CharacterID); err == nil && corpID > 0 {
			if _, seen := corpTokens[corpID]; !seen {
				corpTokens[corpID] = token
				corpOrder = append(corpOrder, corpID)
			}
		}
	}
	for _, corpID := range corpOrder {
		jobs, err := s.esi.GetCorporationIndustryJobs(corpID, corpTokens[corpID])
		if err != nil {
			// Needs the Factory Manager role (or Director). Without it the
			// character list still covers personal-blueprint jobs.
			log.Printf("[IndustryTracking] corp %d jobs: %v", corpID, err)
			errs = append(errs, fmt.Sprintf("corporation jobs: %v", err))
			continue
		}
		for _, j := range jobs {
			if !mine[j.InstallerID] {
				continue // a corp mate's job, not one of this account's
			}
			if _, have := byID[j.JobID]; have {
				continue
			}
			byID[j.JobID] = esiJobToTracked(j, j.InstallerID, int64(corpID))
		}
	}
	out := make([]db.IndustryESIJob, 0, len(byID))
	for _, j := range byID {
		out = append(out, j)
	}
	return out, errs
}

// rematchIndustryTracking reruns the matcher over what's stored and saves
// the result. Cheap: no ESI calls.
func (s *Server) rematchIndustryTracking(userID string) error {
	tasks, err := s.db.ListIndustryTrackingTasksForUser(userID)
	if err != nil {
		return err
	}
	jobs, err := s.db.ListIndustryESIJobsForUser(userID, "")
	if err != nil {
		return err
	}
	links, err := s.db.ListIndustryTaskJobLinksForUser(userID)
	if err != nil {
		return err
	}
	autoLinks, statuses := matchIndustryTracking(tasks, jobs, links)
	return s.db.ApplyIndustryTrackingForUser(userID, autoLinks, statuses)
}

// POST /api/auth/industry/tracking/sync  {"force": bool}
func (s *Server) handleAuthIndustryTrackingSync(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if s.db == nil || s.esi == nil {
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	var req struct {
		Force bool `json:"force"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req) // empty body = not forced

	mu := trackingSyncLock(userID)
	mu.Lock()
	defer mu.Unlock()

	state, err := s.db.GetIndustryTrackingSyncForUser(userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read sync state: "+err.Error())
		return
	}
	fetched := false
	if last, ok := parseRFC3339(state.SyncedAt); req.Force || !ok || time.Since(last) >= trackingSyncMinInterval {
		jobs, errs := s.fetchTrackedIndustryJobs(userID)
		if err := s.db.UpsertIndustryESIJobsForUser(userID, jobs); err != nil {
			writeError(w, http.StatusInternalServerError, "store jobs: "+err.Error())
			return
		}
		state = db.IndustryTrackingSyncState{
			SyncedAt: time.Now().UTC().Format(time.RFC3339),
			Errors:   strings.Join(errs, "; "),
		}
		if err := s.db.SetIndustryTrackingSyncForUser(userID, state); err != nil {
			log.Printf("[IndustryTracking] save sync state: %v", err)
		}
		fetched = true
	}
	if err := s.rematchIndustryTracking(userID); err != nil {
		writeError(w, http.StatusInternalServerError, "match jobs: "+err.Error())
		return
	}
	writeJSON(w, map[string]interface{}{
		"ok":        true,
		"fetched":   fetched,
		"synced_at": state.SyncedAt,
		"errors":    state.Errors,
	})
}

type trackedJobView struct {
	db.IndustryESIJob
	CharacterName string `json:"character_name,omitempty"`
	ProductName   string `json:"product_name,omitempty"`
	Source        string `json:"source,omitempty"`  // "auto" | "manual" for linked jobs
	Ignored       bool   `json:"ignored,omitempty"` // manually marked as no step's
	// TaskID/ProjectID say where an unmatched-here job went instead, so the
	// picker can show "linked to navy" rather than hide it.
	TaskID    int64 `json:"task_id,omitempty"`
	ProjectID int64 `json:"project_id,omitempty"`
}

type trackedTaskView struct {
	TaskID     int64            `json:"task_id"`
	Tracking   string           `json:"tracking"`
	LinkedRuns int64            `json:"linked_runs"`
	DoneRuns   int64            `json:"done_runs"`
	Running    int              `json:"running"`
	NextEnd    string           `json:"next_end,omitempty"`
	LastEnd    string           `json:"last_end,omitempty"`
	Jobs       []trackedJobView `json:"jobs"`
}

// GET /api/auth/industry/projects/{projectID}/tracking
//
// Per step: how it is tracked and the EVE jobs counted toward it. Plus the
// EVE jobs started since the batch was made that no step of it claimed —
// the list the "Link a job" picker offers.
func (s *Server) handleAuthIndustryProjectTracking(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	projectID, err := strconv.ParseInt(r.PathValue("projectID"), 10, 64)
	if err != nil || projectID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid project id")
		return
	}
	tasks, err := s.db.ListIndustryTrackingTasksForUser(userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var projectCreated string
	taskProject := map[int64]int64{}
	inProject := map[int64]db.IndustryTrackingTask{}
	for _, t := range tasks {
		taskProject[t.TaskID] = t.ProjectID
		if t.ProjectID == projectID {
			inProject[t.TaskID] = t
			projectCreated = t.ProjectCreatedAt
		}
	}
	jobs, err := s.db.ListIndustryESIJobsForUser(userID, "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	links, err := s.db.ListIndustryTaskJobLinksForUser(userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	linkByJob := map[int64]db.IndustryTaskJobLink{}
	for _, l := range links {
		linkByJob[l.JobID] = l
	}

	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()
	names := map[int64]string{}
	for _, sess := range s.sessions.ListForUser(userID) {
		names[sess.CharacterID] = sess.CharacterName
	}
	view := func(j db.IndustryESIJob) trackedJobView {
		v := trackedJobView{IndustryESIJob: j, CharacterName: names[j.CharacterID]}
		if sdeData != nil {
			if t, ok := sdeData.Types[j.ProductTypeID]; ok {
				v.ProductName = t.Name
			}
		}
		return v
	}

	byTask := map[int64]*trackedTaskView{}
	for id, t := range inProject {
		mode := t.Tracking
		if mode == "" {
			mode = db.IndustryTrackingAuto
		}
		byTask[id] = &trackedTaskView{TaskID: id, Tracking: mode, Jobs: []trackedJobView{}}
	}

	// Unmatched: started since the batch (less the grace), not linked to a
	// step of this batch. Jobs that went to another batch are included and
	// say where — that's the case the user most needs to move by hand.
	var since time.Time
	if created, ok := parseRFC3339(projectCreated); ok {
		since = created.Add(-trackingGrace)
	}
	unmatched := []trackedJobView{}
	for _, j := range jobs {
		l, linked := linkByJob[j.JobID]
		if linked && l.TaskID > 0 {
			if tv := byTask[l.TaskID]; tv != nil {
				v := view(j)
				v.Source = l.Source
				tv.Jobs = append(tv.Jobs, v)
				if jobCounts(j) {
					tv.LinkedRuns += int64(j.Runs)
					if jobRunning(j) {
						tv.Running++
						if tv.NextEnd == "" || j.EndDate < tv.NextEnd {
							tv.NextEnd = j.EndDate
						}
					} else {
						tv.DoneRuns += int64(j.Runs)
					}
					if j.EndDate > tv.LastEnd {
						tv.LastEnd = j.EndDate
					}
				}
				continue
			}
		}
		start, ok := parseRFC3339(j.StartDate)
		if !ok || (!since.IsZero() && start.Before(since)) {
			continue
		}
		v := view(j)
		if linked {
			if l.TaskID == 0 {
				v.Ignored = true
			} else {
				v.TaskID = l.TaskID
				v.ProjectID = taskProject[l.TaskID]
			}
			v.Source = l.Source
		}
		unmatched = append(unmatched, v)
	}

	out := make([]trackedTaskView, 0, len(byTask))
	for _, tv := range byTask {
		sort.Slice(tv.Jobs, func(a, b int) bool { return tv.Jobs[a].StartDate > tv.Jobs[b].StartDate })
		out = append(out, *tv)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].TaskID < out[b].TaskID })

	state, _ := s.db.GetIndustryTrackingSyncForUser(userID)
	writeJSON(w, map[string]interface{}{
		"tasks":     out,
		"unmatched": unmatched,
		"synced_at": state.SyncedAt,
		"errors":    state.Errors,
	})
}

// POST /api/auth/industry/tracking/link  {"job_id": 1, "task_id": 2}
// task_id 0 marks the job as belonging to no step.
func (s *Server) handleAuthIndustryTrackingLink(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	var req struct {
		JobID  int64 `json:"job_id"`
		TaskID int64 `json:"task_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.JobID <= 0 || req.TaskID < 0 {
		writeError(w, http.StatusBadRequest, "job_id and task_id required")
		return
	}
	if err := s.db.SetIndustryTaskJobLinkForUser(userID, req.JobID, req.TaskID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "step not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.finishTrackingEdit(w, userID)
}

// POST /api/auth/industry/tracking/reset  {"job_id": 1}
// Drops the user's correction so the job is matched automatically again.
func (s *Server) handleAuthIndustryTrackingReset(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	var req struct {
		JobID int64 `json:"job_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.JobID <= 0 {
		writeError(w, http.StatusBadRequest, "job_id required")
		return
	}
	if err := s.db.ClearIndustryTaskJobLinkForUser(userID, req.JobID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.finishTrackingEdit(w, userID)
}

// POST /api/auth/industry/tracking/mode  {"task_ids": [1], "mode": "auto"}
func (s *Server) handleAuthIndustryTrackingMode(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	var req struct {
		TaskIDs []int64 `json:"task_ids"`
		Mode    string  `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.TaskIDs) == 0 {
		writeError(w, http.StatusBadRequest, "task_ids and mode required")
		return
	}
	if err := s.db.SetIndustryTaskTrackingForUser(userID, req.TaskIDs, req.Mode); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.finishTrackingEdit(w, userID)
}

func (s *Server) finishTrackingEdit(w http.ResponseWriter, userID string) {
	if err := s.rematchIndustryTracking(userID); err != nil {
		writeError(w, http.StatusInternalServerError, "match jobs: "+err.Error())
		return
	}
	writeJSON(w, map[string]interface{}{"ok": true})
}
