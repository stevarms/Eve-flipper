package db

import (
	"testing"
	"time"
)

func TestIncomeSessionsLifecycle(t *testing.T) {
	d := openTestDB(t)
	start := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)

	if s, err := d.GetActiveIncomeSession("alice"); err != nil || s != nil {
		t.Fatalf("fresh user: session=%v err=%v", s, err)
	}

	first, err := d.StartIncomeSession("alice", "all", []int64{90, 91}, start,
		IncomeSessionBaseline{WalletISK: 1e6, Items: map[int32]int64{34: 500}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := d.GetActiveIncomeSession("alice")
	if err != nil || got == nil {
		t.Fatalf("active: %v %v", got, err)
	}
	if got.ID != first.ID || got.Baseline.WalletISK != 1e6 || got.Baseline.Items[34] != 500 || len(got.CharacterIDs) != 2 {
		t.Fatalf("round trip lost data: %+v baseline=%+v", got, got.Baseline)
	}
	if s, _ := d.GetActiveIncomeSession("bob"); s != nil {
		t.Fatalf("bob sees alice's session")
	}

	// Starting again ends the first one without a summary.
	second, err := d.StartIncomeSession("alice", "90", []int64{90}, start.Add(time.Hour), IncomeSessionBaseline{})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.EndIncomeSession("alice", second.ID, start.Add(2*time.Hour),
		&IncomeSessionSummary{ElapsedHours: 1, NetISK: 5e6, ISKPerHour: 5e6}); err != nil {
		t.Fatal(err)
	}
	if err := d.EndIncomeSession("alice", second.ID, start.Add(3*time.Hour), nil); err == nil {
		t.Fatal("ending an ended session must fail")
	}
	if s, _ := d.GetActiveIncomeSession("alice"); s != nil {
		t.Fatalf("still active after end: %+v", s)
	}

	list, err := d.ListIncomeSessions("alice", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != second.ID || list[0].Summary == nil || list[0].Summary.ISKPerHour != 5e6 {
		t.Fatalf("list = %+v", list)
	}
	if list[1].Summary != nil {
		t.Fatalf("superseded session should have no summary: %+v", list[1].Summary)
	}
}
