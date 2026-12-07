package engine

import (
	"math"
	"testing"
	"time"

	"eve-flipper/internal/esi"
)

func TestComputeIncomeRateSessionCountsLootAndWallet(t *testing.T) {
	start := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)
	now := start.Add(30 * time.Minute)
	got := ComputeIncomeRate(IncomeRateInput{
		Baseline: &IncomeBaseline{
			StartedAt: start,
			WalletISK: 1_000_000,
			Items:     map[int32]int64{100: 1000, 200: 5},
		},
		Now:              now,
		CurrentWalletISK: 1_200_000,
		HasCurrentWallet: true,
		// 100 is ammo (used 400), 200 unchanged, 300 is salvage picked up, 400 has no price.
		CurrentItems:    map[int32]int64{100: 600, 200: 5, 300: 10, 400: 2},
		HasCurrentItems: true,
		Journal: []esi.WalletJournalEntry{
			{ID: 1, Date: "2026-12-07T01:10:00Z", RefType: "bounty_prizes", Amount: 250_000, FirstPartyID: 1000125, SecondPartyID: 90},
			{ID: 2, Date: "2026-12-07T01:20:00Z", RefType: "player_donation", Amount: -50_000, FirstPartyID: 90, SecondPartyID: 91},
			{ID: 3, Date: "2026-12-07T01:21:00Z", RefType: "market_transaction", Amount: -50_000, FirstPartyID: 90, SecondPartyID: 5},
			{ID: 4, Date: "2026-12-07T00:50:00Z", RefType: "bounty_prizes", Amount: 999_999}, // before start
			{ID: 1, Date: "2026-12-07T01:10:00Z", RefType: "bounty_prizes", Amount: 250_000}, // duplicate
		},
		OwnCharacterIDs: []int64{90, 91},
		Prices:          map[int32]float64{100: 10, 300: 50_000},
	})

	if got.Mode != "session" {
		t.Fatalf("mode = %q", got.Mode)
	}
	if got.WalletDelta != 200_000 {
		t.Errorf("wallet delta = %v, want balance change 200000", got.WalletDelta)
	}
	if got.JournalIncome != 250_000 || got.JournalSpend != -50_000 {
		t.Errorf("journal income/spend = %v/%v, want 250000/-50000 (internal donation excluded)", got.JournalIncome, got.JournalSpend)
	}
	if got.ItemsGained != 500_000 || got.ItemsLost != -4_000 {
		t.Errorf("items gained/lost = %v/%v, want 500000/-4000", got.ItemsGained, got.ItemsLost)
	}
	if got.UnpricedTypes != 1 {
		t.Errorf("unpriced = %d, want 1", got.UnpricedTypes)
	}
	if len(got.Items) != 3 || got.Items[0].TypeID != 300 {
		t.Errorf("items = %+v, want 3 with salvage first", got.Items)
	}
	wantNet := 200_000.0 + 496_000
	if got.NetISK != wantNet {
		t.Errorf("net = %v, want %v", got.NetISK, wantNet)
	}
	if math.Abs(got.ISKPerHour-wantNet*2) > 1e-6 {
		t.Errorf("isk/h = %v, want %v", got.ISKPerHour, wantNet*2)
	}
}

func TestComputeIncomeRateJournalWindow(t *testing.T) {
	now := time.Date(2026, 12, 7, 2, 0, 0, 0, time.UTC)
	got := ComputeIncomeRate(IncomeRateInput{
		WindowStart: now.Add(-time.Hour),
		Now:         now,
		Journal: []esi.WalletJournalEntry{
			{ID: 1, Date: "2026-12-07T01:30:00Z", RefType: "bounty_prizes", Amount: 3_000_000},
			{ID: 2, Date: "2026-12-07T01:40:00Z", RefType: "ess_escrow_transfer", Amount: 1_000_000},
			{ID: 3, Date: "2026-12-07T00:30:00Z", RefType: "bounty_prizes", Amount: 9_000_000},
		},
	})
	if got.Mode != "journal" || got.NetISK != 4_000_000 || got.ISKPerHour != 4_000_000 {
		t.Fatalf("got mode=%s net=%v isk/h=%v", got.Mode, got.NetISK, got.ISKPerHour)
	}
	if len(got.Categories) != 2 || got.Categories[0].RefType != "bounty_prizes" {
		t.Errorf("categories = %+v", got.Categories)
	}
}

func TestComputeIncomeRateElapsedEndsAtLogout(t *testing.T) {
	start := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)
	got := ComputeIncomeRate(IncomeRateInput{
		Baseline:         &IncomeBaseline{StartedAt: start},
		Now:              start.Add(90 * time.Minute),
		ElapsedEnd:       start.Add(30 * time.Minute),
		CurrentWalletISK: 1_000_000,
		HasCurrentWallet: true,
		Journal: []esi.WalletJournalEntry{
			// Paid out after logout but before the stop: still this session's.
			{ID: 1, Date: "2026-12-07T02:10:00Z", RefType: "bounty_prizes", Amount: 1_000_000},
		},
	})
	if got.ElapsedHours != 0.5 || got.ISKPerHour != 2_000_000 {
		t.Errorf("elapsed=%v isk/h=%v, want 0.5h and 2M", got.ElapsedHours, got.ISKPerHour)
	}
	if got.JournalIncome != 1_000_000 {
		t.Errorf("journal income = %v, want the post-logout payout counted", got.JournalIncome)
	}
}

func TestComputeIncomeRateEarlySessionIsBounded(t *testing.T) {
	start := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)
	got := ComputeIncomeRate(IncomeRateInput{
		Baseline:         &IncomeBaseline{StartedAt: start, WalletISK: 0},
		Now:              start.Add(2 * time.Second),
		CurrentWalletISK: 100,
		HasCurrentWallet: true,
	})
	if got.ISKPerHour != 100*60 {
		t.Errorf("isk/h = %v, want floor at one minute (6000)", got.ISKPerHour)
	}
}
