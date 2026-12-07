package db

import (
	"testing"
	"time"
)

func TestNetWorthSnapshotsAndSettings(t *testing.T) {
	d := openTestDB(t)
	day1 := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

	if s, err := d.GetLatestNetWorthSnapshot("alice"); err != nil || s != nil {
		t.Fatalf("fresh: %v %v", s, err)
	}
	if err := d.UpsertNetWorthSnapshot("alice", day1, 100, `{"a":1}`); err != nil {
		t.Fatal(err)
	}
	// Same day again replaces the figure.
	if err := d.UpsertNetWorthSnapshot("alice", day1.Add(5*time.Hour), 150, `{"a":2}`); err != nil {
		t.Fatal(err)
	}
	if err := d.UpsertNetWorthSnapshot("alice", day1.AddDate(0, 0, 2), 200, `{"a":3}`); err != nil {
		t.Fatal(err)
	}
	latest, err := d.GetLatestNetWorthSnapshot("alice")
	if err != nil || latest == nil || latest.TotalISK != 200 || latest.Detail != `{"a":3}` || latest.Date != "2026-12-07" {
		t.Fatalf("latest = %+v err=%v", latest, err)
	}
	hist, err := d.ListNetWorthHistory("alice", day1.AddDate(0, 0, -1))
	if err != nil || len(hist) != 2 || hist[0].TotalISK != 150 || hist[1].Date != "2026-12-07" {
		t.Fatalf("history = %+v err=%v", hist, err)
	}
	if h, _ := d.ListNetWorthHistory("bob", day1.AddDate(0, 0, -1)); len(h) != 0 {
		t.Fatalf("bob sees alice's history: %+v", h)
	}

	if ids, err := d.GetNetWorthExcludedCorps("alice"); err != nil || len(ids) != 0 {
		t.Fatalf("default exclusions = %v %v", ids, err)
	}
	if err := d.SetNetWorthExcludedCorps("alice", []int64{98000002, 0, 98000001, 98000002}); err != nil {
		t.Fatal(err)
	}
	ids, _ := d.GetNetWorthExcludedCorps("alice")
	if len(ids) != 2 || ids[0] != 98000001 || ids[1] != 98000002 {
		t.Fatalf("exclusions = %v", ids)
	}
}
