package api

import (
	"testing"

	"eve-flipper/internal/engine"
	"eve-flipper/internal/esi"
	"eve-flipper/internal/sde"
)

func suggestRow() profitableScanRow {
	return profitableScanRow{
		ProductTypeID: 10, ProductName: "Widget", Owned: true, IsBPO: true, OwnedQuantity: 1,
		ScanMode: "t1_mfg", Runs: 1, TotalQuantity: 1, OutputQtyPerRun: 1,
		OptimalBuildCost: 100, ManufacturingTime: 60, ProductDailyVolume: 100,
		RegionalAvgPrice30d: 200, RegionalAvgPrice7d: 190, UnitAskPrice: 210,
	}
}

func none(int32) int64 { return 0 }

func TestGroundedUnitPriceTakesTheLowest(t *testing.T) {
	r := suggestRow()
	if got := groundedUnitPrice(r); got != 190 {
		t.Errorf("falling week: got %v", got)
	}
	r.RegionalAvgPrice7d, r.UnitAskPrice = 0, 150
	if got := groundedUnitPrice(r); got != 150 {
		t.Errorf("ask under the average: got %v", got)
	}
	r.RegionalAvgPrice30d = 0
	if got := groundedUnitPrice(r); got != 0 {
		t.Errorf("no history: got %v", got)
	}
}

func TestPickBuildRows(t *testing.T) {
	pick := func(mod func(*profitableScanRow)) []buildPick {
		r := suggestRow()
		mod(&r)
		return pickBuildRows([]profitableScanRow{r}, 1, buildSuggestRequest{}, none)
	}
	if got := pick(func(*profitableScanRow) {}); len(got) != 1 || got[0].runs != 140 {
		t.Fatalf("plain BPO: %+v", got)
	}
	if got := pick(func(r *profitableScanRow) { r.IsBPO = false; r.AvailableRuns = 7 }); len(got) != 1 || got[0].runs != 7 {
		t.Errorf("a copy is limited to its runs: %+v", got)
	}
	for name, mod := range map[string]func(*profitableScanRow){
		"unowned":          func(r *profitableScanRow) { r.Owned = false },
		"no trade history": func(r *profitableScanRow) { r.RegionalAvgPrice30d = 0 },
		"losing money":     func(r *profitableScanRow) { r.OptimalBuildCost = 250 },
		"nobody buys it":   func(r *profitableScanRow) { r.ProductDailyVolume = 0 },
		"spent copy":       func(r *profitableScanRow) { r.IsBPO = false },
	} {
		if got := pick(mod); len(got) != 0 {
			t.Errorf("%s was picked", name)
		}
	}
	// Invention runs in whole copies, and only as many as the source copies
	// can be expected to yield.
	got := pick(func(r *profitableScanRow) {
		r.ScanMode, r.OutputBPCRuns, r.InventionProbability, r.AttemptsCap = "t2_invention", 10, 0.4, 5
	})
	if len(got) != 1 || got[0].runs != 20 {
		t.Errorf("invention: %+v", got)
	}
	// A month of stock already waiting to sell means no new batch.
	stocked := pickBuildRows([]profitableScanRow{suggestRow()}, 1, buildSuggestRequest{}, func(int32) int64 { return 400 })
	if len(stocked) != 0 {
		t.Error("picked a product that is already overstocked")
	}
}

func TestBuildCandidateSplitsFeesFromMaterials(t *testing.T) {
	c := buildCandidate(3, buildPick{row: suggestRow(), netUnit: 190, parallel: 2}, &engine.IndustryAnalysis{
		Runs: 5, TotalQuantity: 5, ManufacturingTime: 200, OptimalBuildCost: 1000,
		FlatMaterials: []*engine.FlatMaterial{{TypeID: 34, Quantity: 100, TotalPrice: 800}},
	}, func(int32, float64) float64 { return 2 })
	if c.OtherCost != 200 || c.JobSeconds != 100 || c.Materials[0].UnitValue != 8 {
		t.Errorf("got %+v", c)
	}
}

func TestUsableStock(t *testing.T) {
	data := &sde.Data{Types: map[int32]*sde.ItemType{
		34:  {ID: 34, CategoryID: 4},
		587: {ID: 587, CategoryID: sdeShipCategoryID},
		900: {ID: 900, CategoryID: sdeBlueprintCategoryID},
	}}
	idx := newPositionAssetIndex("Pilot", []esi.CharacterAsset{
		{ItemID: 1, TypeID: 34, LocationID: 60003760, Quantity: 100},
		{ItemID: 2, TypeID: 34, LocationID: 60008494, Quantity: 40},
		{ItemID: 3, TypeID: 587, LocationID: 60003760, Quantity: 1, IsSingleton: true},
		{ItemID: 4, TypeID: 34, LocationID: 3, Quantity: 999},                          // aboard the ship
		{ItemID: 5, TypeID: 587, LocationID: 60003760, Quantity: 2},                    // packaged
		{ItemID: 6, TypeID: 900, LocationID: 60003760, Quantity: 1, IsSingleton: true}, // blueprint
	})
	units := map[int32]engine.BuildStock{}
	addUsableStock(units, &idx, data, func(station int64) bool { return station == 60003760 })
	if units[34] != (engine.BuildStock{Near: 100, Far: 40}) {
		t.Errorf("minerals: %+v", units[34])
	}
	if units[587].Near != 2 {
		t.Errorf("only packaged hulls are stock: %+v", units[587])
	}
	if _, ok := units[900]; ok {
		t.Error("a blueprint is not a material")
	}
	takeStock(units, 34, 50)
	if units[34] != (engine.BuildStock{Near: 90}) {
		t.Errorf("after reserving 50: %+v", units[34])
	}
	takeStock(units, 34, 500)
	if units[34] != (engine.BuildStock{}) {
		t.Errorf("after reserving more than held: %+v", units[34])
	}
}
