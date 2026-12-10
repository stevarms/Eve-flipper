package api

import (
	"sort"
	"strings"
	"time"

	"eve-flipper/internal/db"
)

// EVE activity ids (ESI activity_id). Reactions show up as 9 or 11
// depending on the job's age; both mean the same thing here.
const (
	esiActivityManufacturing = 1
	esiActivityResearchTE    = 3
	esiActivityResearchME    = 4
	esiActivityCopying       = 5
	esiActivityInvention     = 8
	esiActivityReaction      = 9
	esiActivityReactionAlt   = 11
)

// trackingGrace lets a job started a little before the batch was saved
// still count: people often install the first job, then save the plan.
const trackingGrace = time.Hour

// taskActivityID maps a step's activity name to an ESI activity id (0 when
// the step's activity has no EVE job equivalent).
func taskActivityID(activity string) int32 {
	switch strings.ToLower(strings.TrimSpace(activity)) {
	case "", "manufacturing", "manufacture":
		return esiActivityManufacturing
	case "research_time", "researching_time_efficiency", "time_efficiency", "te":
		return esiActivityResearchTE
	case "research_material", "researching_material_efficiency", "material_efficiency", "me":
		return esiActivityResearchME
	case "copy", "copying":
		return esiActivityCopying
	case "invention":
		return esiActivityInvention
	case "reaction", "reactions":
		return esiActivityReaction
	}
	return 0
}

func jobActivityID(id int32) int32 {
	if id == esiActivityReactionAlt {
		return esiActivityReaction
	}
	return id
}

// jobCounts says whether a job's runs count toward a step at all. Cancelled
// and reverted jobs produced nothing.
func jobCounts(j db.IndustryESIJob) bool {
	switch strings.ToLower(j.Status) {
	case "cancelled", "reverted":
		return false
	}
	return true
}

func jobRunning(j db.IndustryESIJob) bool {
	switch strings.ToLower(j.Status) {
	case "active", "paused":
		return true
	}
	return false
}

// trackableProject reports whether a batch's steps should pick up jobs. A
// draft was never committed; a completed or archived batch is finished, and
// letting it claim jobs would starve the batch you are actually running.
func trackableProject(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case db.IndustryProjectStatusDraft, db.IndustryProjectStatusCompleted, db.IndustryProjectStatusArchived:
		return false
	}
	return true
}

func parseRFC3339(v string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(v))
	return t, err == nil
}

// matchIndustryTracking decides which EVE jobs count toward which steps and
// what each auto-tracked step's status should be.
//
// Rules:
//   - Manual links are fixed. A manual link to task 0 removes the job from
//     matching altogether.
//   - Otherwise a job matches steps with the same activity and product, in
//     batches that are open and were created before the job started (less
//     an hour's grace).
//   - Jobs are handed out oldest first, each to the oldest batch's step that
//     still has runs left to fill. Splitting a step into different job sizes
//     than planned is fine: only the run total matters. A job with no step
//     left to fill stays unmatched rather than overfilling one.
//
// Statuses, for auto-tracked steps only: any job still running → active;
// runs from finished jobs covering the target → completed; some runs but not
// enough → active (more jobs to install); no jobs → whatever the planner
// said, except that active/paused/completed fall back to planned, since only
// a job could have put them there.
func matchIndustryTracking(
	tasks []db.IndustryTrackingTask,
	jobs []db.IndustryESIJob,
	links []db.IndustryTaskJobLink,
) (autoLinks []db.IndustryTaskJobLink, statuses map[int64]string) {
	taskByID := make(map[int64]db.IndustryTrackingTask, len(tasks))
	for _, t := range tasks {
		taskByID[t.TaskID] = t
	}
	jobByID := make(map[int64]db.IndustryESIJob, len(jobs))
	for _, j := range jobs {
		jobByID[j.JobID] = j
	}

	manual := map[int64]int64{}
	for _, l := range links {
		if l.Source == db.IndustryLinkSourceManual {
			manual[l.JobID] = l.TaskID
		}
	}

	filled := map[int64]int64{}
	linkedJobs := map[int64][]db.IndustryESIJob{}
	for jobID, taskID := range manual {
		j, ok := jobByID[jobID]
		if !ok || taskID <= 0 {
			continue
		}
		linkedJobs[taskID] = append(linkedJobs[taskID], j)
		if jobCounts(j) {
			filled[taskID] += int64(j.Runs)
		}
	}

	// Candidate steps, oldest batch first (tasks arrive in that order from
	// the DB; sort again so the rule doesn't depend on the caller).
	candidates := make([]db.IndustryTrackingTask, 0, len(tasks))
	for _, t := range tasks {
		if !trackableProject(t.ProjectStatus) || t.Status == db.IndustryTaskStatusCancelled {
			continue
		}
		if taskActivityID(t.Activity) == 0 || t.ProductTypeID <= 0 || t.TargetRuns <= 0 {
			continue
		}
		candidates = append(candidates, t)
	}
	sort.SliceStable(candidates, func(a, b int) bool {
		if candidates[a].ProjectCreatedAt != candidates[b].ProjectCreatedAt {
			return candidates[a].ProjectCreatedAt < candidates[b].ProjectCreatedAt
		}
		if candidates[a].ProjectID != candidates[b].ProjectID {
			return candidates[a].ProjectID < candidates[b].ProjectID
		}
		return candidates[a].TaskID < candidates[b].TaskID
	})

	ordered := append([]db.IndustryESIJob(nil), jobs...)
	sort.SliceStable(ordered, func(a, b int) bool {
		if ordered[a].StartDate != ordered[b].StartDate {
			return ordered[a].StartDate < ordered[b].StartDate
		}
		return ordered[a].JobID < ordered[b].JobID
	})

	for _, j := range ordered {
		if _, pinned := manual[j.JobID]; pinned || !jobCounts(j) {
			continue
		}
		start, ok := parseRFC3339(j.StartDate)
		if !ok {
			continue
		}
		act := jobActivityID(j.ActivityID)
		for _, t := range candidates {
			if taskActivityID(t.Activity) != act || t.ProductTypeID != j.ProductTypeID {
				continue
			}
			created, ok := parseRFC3339(t.ProjectCreatedAt)
			if !ok || start.Before(created.Add(-trackingGrace)) {
				continue
			}
			if filled[t.TaskID] >= int64(t.TargetRuns) {
				continue
			}
			filled[t.TaskID] += int64(j.Runs)
			linkedJobs[t.TaskID] = append(linkedJobs[t.TaskID], j)
			autoLinks = append(autoLinks, db.IndustryTaskJobLink{JobID: j.JobID, TaskID: t.TaskID, Source: db.IndustryLinkSourceAuto})
			break
		}
	}

	statuses = map[int64]string{}
	for _, t := range tasks {
		if t.Tracking == db.IndustryTrackingManual || !trackableProject(t.ProjectStatus) || t.Status == db.IndustryTaskStatusCancelled {
			continue
		}
		next := derivedTaskStatus(t, linkedJobs[t.TaskID])
		if next != "" && next != t.Status {
			statuses[t.TaskID] = next
		}
	}
	return autoLinks, statuses
}

func derivedTaskStatus(t db.IndustryTrackingTask, linked []db.IndustryESIJob) string {
	var running bool
	var doneRuns, countedRuns int64
	for _, j := range linked {
		if !jobCounts(j) {
			continue
		}
		countedRuns += int64(j.Runs)
		if jobRunning(j) {
			running = true
		} else {
			doneRuns += int64(j.Runs)
		}
	}
	switch {
	case running:
		return db.IndustryTaskStatusActive
	case countedRuns > 0 && doneRuns >= int64(t.TargetRuns):
		return db.IndustryTaskStatusCompleted
	case countedRuns > 0:
		return db.IndustryTaskStatusActive
	}
	switch t.Status {
	case db.IndustryTaskStatusActive, db.IndustryTaskStatusPaused, db.IndustryTaskStatusCompleted:
		return db.IndustryTaskStatusPlanned
	}
	return ""
}
