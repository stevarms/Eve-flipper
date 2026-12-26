package db

import "testing"

// "Build it instead" adds one step to a running batch and re-points the rows
// that need its product; "buy it instead" cancels that step again.
func TestIndustryPlanAddsAComponentStepToARunningBatch(t *testing.T) {
	d := openTestDB(t)
	defer d.Close()
	const user = "u1"
	project, err := d.CreateIndustryProjectForUser(user, IndustryProjectCreateInput{Name: "Batch"})
	if err != nil {
		t.Fatal(err)
	}
	apply := func(patch IndustryPlanPatch) {
		t.Helper()
		if _, err := d.ApplyIndustryPlanForUser(user, project.ID, patch); err != nil {
			t.Fatal(err)
		}
	}
	load := func() (IndustryProjectSnapshot, map[int32]IndustryMaterialDiff) {
		t.Helper()
		snap, err := d.GetIndustryProjectSnapshotForUser(user, project.ID)
		if err != nil {
			t.Fatal(err)
		}
		byType := map[int32]IndustryMaterialDiff{}
		for _, m := range snap.MaterialDiff {
			byType[m.TypeID] = m
		}
		return snap, byType
	}

	apply(IndustryPlanPatch{
		ProjectStatus: "active",
		Tasks:         []IndustryTaskPlanInput{{Name: "manufacturing Hull", Activity: "manufacturing", ProductTypeID: 100, TargetRuns: 1}},
		Materials:     []IndustryMaterialPlanInput{{TaskID: -1, TypeID: 200, TypeName: "Part", RequiredQty: 30, BuyQty: 30}},
	})
	snap, _ := load()
	hull := snap.Tasks[0].ID

	apply(IndustryPlanPatch{
		Tasks: []IndustryTaskPlanInput{{Name: "manufacturing Part", Activity: "manufacturing", ProductTypeID: 200, TargetRuns: 30}},
		Materials: []IndustryMaterialPlanInput{
			{TaskID: -1, TypeID: 34, TypeName: "Tritanium", RequiredQty: 3000, BuyQty: 3000},
			{TaskID: hull, TypeID: 200, TypeName: "Part", RequiredQty: 30, BuildQty: 30, Source: "build"},
		},
	})
	snap, diff := load()
	if snap.Project.Status != "active" || len(snap.Tasks) != 2 || len(snap.Materials) != 2 {
		t.Fatalf("status %q, %d tasks, %d rows; want an active batch with 2 of each", snap.Project.Status, len(snap.Tasks), len(snap.Materials))
	}
	if diff[200].BuildQty != 30 || diff[200].BuyQty != 0 || diff[34].BuyQty != 3000 {
		t.Errorf("after build instead: %+v", diff)
	}

	var part int64
	for _, task := range snap.Tasks {
		if task.ProductTypeID == 200 {
			part = task.ID
		}
	}
	apply(IndustryPlanPatch{Materials: []IndustryMaterialPlanInput{{TaskID: hull, TypeID: 200, TypeName: "Part", RequiredQty: 30, BuyQty: 30}}})
	if _, err := d.UpdateIndustryTaskStatusForUser(user, part, "cancelled", nil); err != nil {
		t.Fatal(err)
	}
	_, diff = load()
	if diff[200].BuyQty != 30 || diff[200].BuildQty != 0 {
		t.Errorf("after buy instead: %+v", diff[200])
	}
	if _, listed := diff[34]; listed {
		t.Error("a cancelled step's materials must leave the shopping list")
	}
}
