package db

import "testing"

func TestCorpLPSetListDelete(t *testing.T) {
	d := openTestDB(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(d.SetCorpLP("u1", CorpLPEntry{HolderCorporationID: 98850211, HolderName: "Infinite Loop Technologies", CorporationID: 1000120, CorporationName: "Federation Navy", LoyaltyPoints: 50000}))
	must(d.SetCorpLP("u1", CorpLPEntry{HolderCorporationID: 98850211, HolderName: "Infinite Loop Technologies", CorporationID: 1000180, CorporationName: "State Protectorate", LoyaltyPoints: 90000}))
	// Updating replaces, it does not add a row.
	must(d.SetCorpLP("u1", CorpLPEntry{HolderCorporationID: 98850211, HolderName: "Infinite Loop Technologies", CorporationID: 1000120, CorporationName: "Federation Navy", LoyaltyPoints: 60000}))

	got, err := d.ListCorpLP("u1")
	must(err)
	if len(got) != 2 || got[0].CorporationName != "State Protectorate" || got[1].LoyaltyPoints != 60000 || got[1].UpdatedAt == "" {
		t.Fatalf("list = %+v", got)
	}
	if other, _ := d.ListCorpLP("u2"); len(other) != 0 {
		t.Fatalf("another user sees %d rows", len(other))
	}
	must(d.SetCorpLP("u1", CorpLPEntry{HolderCorporationID: 98850211, CorporationID: 1000180, LoyaltyPoints: 0}))
	if got, _ := d.ListCorpLP("u1"); len(got) != 1 {
		t.Fatalf("zero should delete, got %+v", got)
	}
	if err := d.SetCorpLP("u1", CorpLPEntry{CorporationID: 1000120, LoyaltyPoints: 5}); err == nil {
		t.Fatal("missing holder should be refused")
	}
}
