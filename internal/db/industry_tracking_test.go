package db

import "testing"

func TestIndustryTrackingHandEditsStickAndManualLinksSurvive(t *testing.T) {
	d := openTestDB(t)
	defer d.Close()
	const user = "user-a"
	project, err := d.CreateIndustryProjectForUser(user, IndustryProjectCreateInput{Name: "navy", Status: IndustryProjectStatusPlanned})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.ApplyIndustryPlanForUser(user, project.ID, IndustryPlanPatch{
		Replace: true,
		Tasks: []IndustryTaskPlanInput{
			{Name: "manufacturing Jackdaw", Activity: "manufacturing", ProductTypeID: 34828, TargetRuns: 18},
			{Name: "manufacturing Raven Navy Issue", Activity: "manufacturing", ProductTypeID: 17636, TargetRuns: 3},
		},
	}); err != nil {
		t.Fatal(err)
	}
	tasks, err := d.ListIndustryTrackingTasksForUser(user)
	if err != nil || len(tasks) != 2 {
		t.Fatalf("tasks: %v %v", tasks, err)
	}
	jackdaw, raven := tasks[0].TaskID, tasks[1].TaskID
	for _, tk := range tasks {
		if tk.Tracking != IndustryTrackingAuto {
			t.Fatalf("new steps start in auto, got %q", tk.Tracking)
		}
	}

	// Sync marks the Jackdaw active.
	if err := d.ApplyIndustryTrackingForUser(user,
		[]IndustryTaskJobLink{{JobID: 100, TaskID: jackdaw}},
		map[int64]string{jackdaw: IndustryTaskStatusActive}); err != nil {
		t.Fatal(err)
	}
	// The user says the Raven is done by hand…
	if _, err := d.UpdateIndustryTaskStatusForUser(user, raven, IndustryTaskStatusCompleted, nil); err != nil {
		t.Fatal(err)
	}
	// …and pins job 200 to it.
	if err := d.SetIndustryTaskJobLinkForUser(user, 200, raven); err != nil {
		t.Fatal(err)
	}
	// A later sync tries to put the Raven back to planned and drops job 100.
	if err := d.ApplyIndustryTrackingForUser(user, nil, map[int64]string{raven: IndustryTaskStatusPlanned}); err != nil {
		t.Fatal(err)
	}

	tasks, _ = d.ListIndustryTrackingTasksForUser(user)
	byID := map[int64]IndustryTrackingTask{}
	for _, tk := range tasks {
		byID[tk.TaskID] = tk
	}
	if byID[raven].Tracking != IndustryTrackingManual || byID[raven].Status != IndustryTaskStatusCompleted {
		t.Fatalf("hand-set Raven must stay completed and manual: %+v", byID[raven])
	}
	if byID[jackdaw].Status != IndustryTaskStatusActive {
		t.Fatalf("auto status on Jackdaw should have stuck: %+v", byID[jackdaw])
	}
	links, _ := d.ListIndustryTaskJobLinksForUser(user)
	if len(links) != 1 || links[0].JobID != 200 || links[0].Source != IndustryLinkSourceManual {
		t.Fatalf("auto links are rebuilt, manual ones kept: %+v", links)
	}

	// A priority-only edit is not a status edit: Jackdaw stays auto.
	p := 5
	if _, err := d.UpdateIndustryTaskStatusForUser(user, jackdaw, IndustryTaskStatusActive, &p); err != nil {
		t.Fatal(err)
	}
	modes, _ := d.IndustryTaskTrackingModesForUser(user, project.ID)
	if modes[jackdaw] != IndustryTrackingAuto {
		t.Fatalf("priority change flipped tracking to %q", modes[jackdaw])
	}

	// Turning auto back on, and clearing the pin.
	if err := d.SetIndustryTaskTrackingForUser(user, []int64{raven}, IndustryTrackingAuto); err != nil {
		t.Fatal(err)
	}
	if err := d.ClearIndustryTaskJobLinkForUser(user, 200); err != nil {
		t.Fatal(err)
	}
	modes, _ = d.IndustryTaskTrackingModesForUser(user, project.ID)
	links, _ = d.ListIndustryTaskJobLinksForUser(user)
	if modes[raven] != IndustryTrackingAuto || len(links) != 0 {
		t.Fatalf("reset failed: modes=%v links=%v", modes, links)
	}

	// Linking to someone else's (or a missing) step is refused.
	if err := d.SetIndustryTaskJobLinkForUser("user-b", 300, raven); err == nil {
		t.Fatal("linking to another user's step must fail")
	}
}

func TestIndustryESIJobsUpsertUpdatesStatus(t *testing.T) {
	d := openTestDB(t)
	defer d.Close()
	job := IndustryESIJob{JobID: 1, CharacterID: 9, ActivityID: 1, ProductTypeID: 34828, Runs: 18, Status: "active", StartDate: "2026-12-02T00:00:00Z"}
	if err := d.UpsertIndustryESIJobsForUser("u", []IndustryESIJob{job}); err != nil {
		t.Fatal(err)
	}
	job.Status, job.CharacterID = "delivered", 0 // corp copy without a character id
	if err := d.UpsertIndustryESIJobsForUser("u", []IndustryESIJob{job}); err != nil {
		t.Fatal(err)
	}
	got, err := d.ListIndustryESIJobsForUser("u", "2026-12-01T00:00:00Z")
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	if got[0].Status != "delivered" || got[0].CharacterID != 9 {
		t.Fatalf("status should update, known character kept: %+v", got[0])
	}
	if old, _ := d.ListIndustryESIJobsForUser("u", "2026-12-03T00:00:00Z"); len(old) != 0 {
		t.Fatalf("since filter: %+v", old)
	}
}
