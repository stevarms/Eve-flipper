package api

import (
	"testing"

	"eve-flipper/internal/db"
)

const (
	jackdaw = int32(34828)
	raven   = int32(17636)
)

func trackTask(id, project int64, created string, product int32, runs int32) db.IndustryTrackingTask {
	return db.IndustryTrackingTask{
		TaskID:           id,
		ProjectID:        project,
		ProjectStatus:    db.IndustryProjectStatusPlanned,
		ProjectCreatedAt: created,
		Activity:         "manufacturing",
		ProductTypeID:    product,
		TargetRuns:       runs,
		Status:           db.IndustryTaskStatusPlanned,
		Tracking:         db.IndustryTrackingAuto,
	}
}

func esiJob(id int64, product int32, runs int32, status, start string) db.IndustryESIJob {
	return db.IndustryESIJob{
		JobID:         id,
		ActivityID:    esiActivityManufacturing,
		ProductTypeID: product,
		Runs:          runs,
		Status:        status,
		StartDate:     start,
	}
}

func linksByJob(links []db.IndustryTaskJobLink) map[int64]int64 {
	out := map[int64]int64{}
	for _, l := range links {
		out[l.JobID] = l.TaskID
	}
	return out
}

func TestMatchIndustryTrackingFillsAStepFromAnySplit(t *testing.T) {
	// Planned as one 18-run job; built as 10 + 8.
	tasks := []db.IndustryTrackingTask{trackTask(1, 1, "2026-12-01T00:00:00Z", jackdaw, 18)}
	jobs := []db.IndustryESIJob{
		esiJob(100, jackdaw, 10, "delivered", "2026-12-02T00:00:00Z"),
		esiJob(101, jackdaw, 8, "active", "2026-12-02T01:00:00Z"),
	}
	links, statuses := matchIndustryTracking(tasks, jobs, nil)
	got := linksByJob(links)
	if got[100] != 1 || got[101] != 1 {
		t.Fatalf("both jobs should count toward the step, got %v", got)
	}
	if statuses[1] != db.IndustryTaskStatusActive {
		t.Fatalf("one job still running: want active, got %q", statuses[1])
	}

	jobs[1].Status = "ready"
	_, statuses = matchIndustryTracking(tasks, jobs, nil)
	if statuses[1] != db.IndustryTaskStatusCompleted {
		t.Fatalf("18 of 18 runs finished: want completed, got %q", statuses[1])
	}
}

func TestMatchIndustryTrackingPartialRunsStayActive(t *testing.T) {
	tasks := []db.IndustryTrackingTask{trackTask(1, 1, "2026-12-01T00:00:00Z", jackdaw, 18)}
	jobs := []db.IndustryESIJob{esiJob(100, jackdaw, 10, "delivered", "2026-12-02T00:00:00Z")}
	_, statuses := matchIndustryTracking(tasks, jobs, nil)
	if statuses[1] != db.IndustryTaskStatusActive {
		t.Fatalf("10 of 18 runs done, nothing running: want active, got %q", statuses[1])
	}
}

func TestMatchIndustryTrackingIgnoresJobsFromBeforeTheBatch(t *testing.T) {
	tasks := []db.IndustryTrackingTask{trackTask(1, 1, "2026-12-10T00:00:00Z", jackdaw, 18)}
	jobs := []db.IndustryESIJob{
		esiJob(100, jackdaw, 18, "delivered", "2026-12-01T00:00:00Z"), // last month's batch
		esiJob(101, jackdaw, 5, "active", "2026-12-09T23:30:00Z"),     // within the hour's grace
	}
	links, _ := matchIndustryTracking(tasks, jobs, nil)
	got := linksByJob(links)
	if _, ok := got[100]; ok {
		t.Fatalf("a job from before the batch existed must not count: %v", got)
	}
	if got[101] != 1 {
		t.Fatalf("a job installed just before saving the batch should count: %v", got)
	}
}

func TestMatchIndustryTrackingFillsTheOldestBatchFirst(t *testing.T) {
	// The same step in two open batches: the older one fills first, the
	// overflow goes to the newer one, and nothing overfills.
	tasks := []db.IndustryTrackingTask{
		trackTask(2, 2, "2026-12-05T00:00:00Z", jackdaw, 10),
		trackTask(1, 1, "2026-12-01T00:00:00Z", jackdaw, 10),
	}
	jobs := []db.IndustryESIJob{
		esiJob(100, jackdaw, 10, "active", "2026-12-06T00:00:00Z"),
		esiJob(101, jackdaw, 10, "active", "2026-12-06T01:00:00Z"),
		esiJob(102, jackdaw, 10, "active", "2026-12-06T02:00:00Z"),
	}
	links, _ := matchIndustryTracking(tasks, jobs, nil)
	got := linksByJob(links)
	if got[100] != 1 || got[101] != 2 {
		t.Fatalf("want job 100 → older batch's step 1, 101 → step 2; got %v", got)
	}
	if _, ok := got[102]; ok {
		t.Fatalf("with both steps full the third job should stay unmatched: %v", got)
	}
}

func TestMatchIndustryTrackingSkipsClosedBatchesAndCancelledJobs(t *testing.T) {
	done := trackTask(1, 1, "2026-12-01T00:00:00Z", jackdaw, 10)
	done.ProjectStatus = db.IndustryProjectStatusCompleted
	draft := trackTask(2, 2, "2026-12-01T00:00:00Z", raven, 3)
	draft.ProjectStatus = db.IndustryProjectStatusDraft
	open := trackTask(3, 3, "2026-12-02T00:00:00Z", jackdaw, 10)
	jobs := []db.IndustryESIJob{
		esiJob(100, jackdaw, 10, "cancelled", "2026-12-03T00:00:00Z"),
		esiJob(101, jackdaw, 10, "active", "2026-12-03T01:00:00Z"),
		esiJob(102, raven, 3, "active", "2026-12-03T00:00:00Z"),
	}
	links, _ := matchIndustryTracking([]db.IndustryTrackingTask{done, draft, open}, jobs, nil)
	got := linksByJob(links)
	if len(got) != 1 || got[101] != 3 {
		t.Fatalf("only the live job should match, to the open batch: %v", got)
	}
}

func TestMatchIndustryTrackingManualLinksWin(t *testing.T) {
	tasks := []db.IndustryTrackingTask{
		trackTask(1, 1, "2026-12-01T00:00:00Z", jackdaw, 10),
		trackTask(2, 2, "2026-12-05T00:00:00Z", jackdaw, 10),
	}
	jobs := []db.IndustryESIJob{
		esiJob(100, jackdaw, 10, "active", "2026-12-06T00:00:00Z"),
		esiJob(101, jackdaw, 10, "active", "2026-12-06T01:00:00Z"),
	}
	manual := []db.IndustryTaskJobLink{
		{JobID: 100, TaskID: 2, Source: db.IndustryLinkSourceManual}, // user moved it
		{JobID: 101, TaskID: 0, Source: db.IndustryLinkSourceManual}, // "not this batch's job"
	}
	links, statuses := matchIndustryTracking(tasks, jobs, manual)
	if len(links) != 0 {
		t.Fatalf("pinned and ignored jobs must not get auto links: %v", links)
	}
	if statuses[2] != db.IndustryTaskStatusActive {
		t.Fatalf("the manually linked job should drive step 2: %v", statuses)
	}
	if _, ok := statuses[1]; ok {
		t.Fatalf("step 1 has no jobs and was planned: no change expected, got %v", statuses)
	}
}

func TestMatchIndustryTrackingLeavesManualStepsAlone(t *testing.T) {
	task := trackTask(1, 1, "2026-12-01T00:00:00Z", jackdaw, 10)
	task.Tracking = db.IndustryTrackingManual
	task.Status = db.IndustryTaskStatusCompleted
	jobs := []db.IndustryESIJob{esiJob(100, jackdaw, 10, "active", "2026-12-02T00:00:00Z")}
	links, statuses := matchIndustryTracking([]db.IndustryTrackingTask{task}, jobs, nil)
	if len(links) != 1 {
		t.Fatalf("a manual step still collects its jobs (shown to the user): %v", links)
	}
	if len(statuses) != 0 {
		t.Fatalf("a hand-set status must not be overwritten: %v", statuses)
	}
}

func TestMatchIndustryTrackingRevertsAutoStatusWhenJobsGo(t *testing.T) {
	// Auto had marked the step active from a job the user then unlinked.
	task := trackTask(1, 1, "2026-12-01T00:00:00Z", jackdaw, 10)
	task.Status = db.IndustryTaskStatusActive
	_, statuses := matchIndustryTracking([]db.IndustryTrackingTask{task}, nil, nil)
	if statuses[1] != db.IndustryTaskStatusPlanned {
		t.Fatalf("want back to planned, got %q", statuses[1])
	}
	task.Status = db.IndustryTaskStatusReady
	_, statuses = matchIndustryTracking([]db.IndustryTrackingTask{task}, nil, nil)
	if _, ok := statuses[1]; ok {
		t.Fatalf("a planner-set ready status is left as is: %v", statuses)
	}
}

func TestMatchIndustryTrackingInventionAndReactions(t *testing.T) {
	inv := trackTask(1, 1, "2026-12-01T00:00:00Z", 24522, 54)
	inv.Activity = "invention"
	rx := trackTask(2, 1, "2026-12-01T00:00:00Z", 16670, 20)
	rx.Activity = "reaction"
	invJob := esiJob(100, 24522, 54, "ready", "2026-12-02T00:00:00Z")
	invJob.ActivityID = esiActivityInvention
	rxJob := esiJob(101, 16670, 20, "active", "2026-12-02T00:00:00Z")
	rxJob.ActivityID = esiActivityReactionAlt
	// A manufacturing job for the same product id must not satisfy invention.
	mfg := esiJob(102, 24522, 54, "active", "2026-12-02T00:00:00Z")
	links, statuses := matchIndustryTracking([]db.IndustryTrackingTask{inv, rx}, []db.IndustryESIJob{invJob, rxJob, mfg}, nil)
	got := linksByJob(links)
	if got[100] != 1 || got[101] != 2 {
		t.Fatalf("invention and reaction (activity 11) jobs should match: %v", got)
	}
	if _, ok := got[102]; ok {
		t.Fatalf("activity must match too: %v", got)
	}
	if statuses[1] != db.IndustryTaskStatusCompleted || statuses[2] != db.IndustryTaskStatusActive {
		t.Fatalf("unexpected statuses %v", statuses)
	}
}
