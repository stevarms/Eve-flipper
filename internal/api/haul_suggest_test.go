package api

import (
	"testing"
	"time"

	"eve-flipper/internal/engine"
	"eve-flipper/internal/esi"
	"eve-flipper/internal/sde"
)

func TestTradedAverages(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	avg30, avg7, daily := tradedAverages([]esi.HistoryEntry{
		{Date: "2026-10-01", Average: 9999, Volume: 9999}, // too old
		{Date: "2026-12-01", Average: 100, Volume: 200},
		{Date: "2026-12-24", Average: 40, Volume: 100},
	}, now)
	if avg30 != 80 || avg7 != 40 || daily != 10 {
		t.Errorf("got %v %v %v", avg30, avg7, daily)
	}
}

func TestHaulItemsUsesOnlyTheHubStation(t *testing.T) {
	data := &sde.Data{Types: map[int32]*sde.ItemType{1: {ID: 1, Name: "Widget", Volume: 1}, 2: {ID: 2, Name: "Dull", Volume: 1}}}
	from := newHubBook([]esi.MarketOrder{
		{TypeID: 1, LocationID: 10, Price: 100, VolumeRemain: 50},
		{TypeID: 1, LocationID: 99, Price: 1, VolumeRemain: 50}, // another station
		{TypeID: 2, LocationID: 10, Price: 100, VolumeRemain: 50},
	}, 10)
	to := newHubBook([]esi.MarketOrder{
		{TypeID: 1, LocationID: 20, Price: 150, VolumeRemain: 5},
		{TypeID: 1, LocationID: 20, Price: 140, VolumeRemain: 5},
		{TypeID: 2, LocationID: 20, Price: 101, VolumeRemain: 5},
	}, 20)
	got := haulItems(from, to, data, engine.HaulOptions{CargoM3: 1000, MaxCapital: 1e6}, 10)
	if len(got) != 1 || got[0].TypeID != 1 || got[0].DestAsk != 140 || len(got[0].Asks) != 1 {
		t.Fatalf("got %+v", got)
	}
}

func TestRankHaulTrips(t *testing.T) {
	line := []engine.HaulLine{{TypeID: 1}}
	rows := rankHaulTrips(map[[2]string]engine.HaulTrip{
		{"Dodixie", "Jita"}: {Lines: line, Profit: 60, InstantProfit: 30, Minutes: 60, ISKPerHour: 60},
		{"Jita", "Dodixie"}: {Lines: line, Profit: 120, Minutes: 60, ISKPerHour: 120},
		{"Jita", "Amarr"}:   {Minutes: 60},
	}, nil, 100)
	if len(rows) != 2 || rows[0].To != "Dodixie" {
		t.Fatalf("got %+v", rows)
	}
	if !rows[0].WorthIt || rows[1].WorthIt {
		t.Error("worth_it should follow the pilot's minimum")
	}
	if rows[1].BackProfit != 120 || rows[1].RoundISKPerHour != 90 || rows[1].SharePaidOnArrival != 50 {
		t.Errorf("round trip: %+v", rows[1])
	}
}

func TestPickHaulHubs(t *testing.T) {
	if len(pickHaulHubs(nil)) != len(haulHubs) {
		t.Error("no names means every hub")
	}
	if got := pickHaulHubs([]string{"dodixie", "Jita", "Nowhere"}); len(got) != 2 {
		t.Errorf("got %+v", got)
	}
}
