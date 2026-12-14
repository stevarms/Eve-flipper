package engine

import (
	"math"
	"testing"

	"eve-flipper/internal/esi"
)

func TestFloatToInt32Saturates(t *testing.T) {
	cases := map[float64]int32{
		-5:     0,
		0:      0,
		1234.9: 1234,
		10e9:   math.MaxInt32, // 10B ISK budget on a 1 ISK item
		math.NaN(): 0,
	}
	for in, want := range cases {
		if got := floatToInt32(in); got != want {
			t.Errorf("floatToInt32(%v) = %d, want %d", in, got, want)
		}
	}
}

func TestMaterialQuantityRoundsBeforeCeil(t *testing.T) {
	// 100 * 10 runs * 0.9 is 900 exactly; float noise must not make it 901.
	if got := materialQuantity(100, 10, 0.9); got != 900 {
		t.Fatalf("materialQuantity = %d, want 900", got)
	}
	if got := materialQuantity(1, 10, 0.5); got != 10 {
		t.Fatalf("never fewer than runs: got %d", got)
	}
	if got := materialQuantity(10_000_000, 500, 1); got != math.MaxInt32 {
		t.Fatalf("overflow should saturate, got %d", got)
	}
}

func TestActivityPlanScalesSplitNodes(t *testing.T) {
	a := &IndustryAnalyzer{}
	child := &MaterialNode{TypeID: 2, TypeName: "Part", Quantity: 10, Activity: "manufacturing", Runs: 10, ShouldBuild: true,
		BuildCost: 50, Blueprint: &BlueprintInfo{BlueprintTypeID: 20, Time: 1000}}
	root := &MaterialNode{TypeID: 1, TypeName: "Ship", Quantity: 10, Activity: "manufacturing", Runs: 10, ShouldBuild: true,
		ShouldSplit: true, BuildUnits: 3, BuyUnits: 7, BuildCost: 100,
		Blueprint: &BlueprintInfo{BlueprintTypeID: 10, Time: 1000}, Children: []*MaterialNode{child}}
	plan := a.buildActivityPlan(root)
	if len(plan) != 2 {
		t.Fatalf("plan = %+v", plan)
	}
	part, ship := plan[0], plan[1]
	if ship.Runs != 3 || math.Abs(ship.TotalCost-30) > 1e-9 || ship.TimeSeconds != 300 {
		t.Errorf("split root should plan its built 3 of 10: %+v", ship)
	}
	if part.Runs != 3 || math.Abs(part.TotalCost-15) > 1e-9 {
		t.Errorf("child of a split node builds only for the built share: %+v", part)
	}
}

func TestThinBookValuesLootDown(t *testing.T) {
	pd := &itemPriceData{MinSellPrice: 300, TotalSellVol: 2, ThinBook: true}
	if got := estimateContractRigValue(pd, 1, false); math.Abs(got-200) > 1e-9 {
		t.Fatalf("thin-book loot = %v, want 200 (2/3 of the ask, not 1.5x)", got)
	}
	pd.ThinBook = false
	if got := estimateContractRigValue(pd, 1, false); got != 300 {
		t.Fatalf("normal loot = %v", got)
	}
}

func TestSellDepthSummaryStopsAtMaxLevels(t *testing.T) {
	var orders []esi.MarketOrder
	for i := 1; i <= 8; i++ {
		orders = append(orders, esi.MarketOrder{Price: float64(i), VolumeRemain: 10})
	}
	d := sellDepthSummary(orders, 5)
	if d.Levels != 5 || d.WorstPrice != 5 || d.TotalVolume != 50 {
		t.Fatalf("depth = %+v, want 5 levels to price 5 with 50 units", d)
	}
}

// A BPO is a reusable asset: its price is not charged to the batch. A BPC is
// used up by the runs, so its whole price is.
func TestBlueprintCostChargesBPCButNotBPO(t *testing.T) {
	base := IndustryParams{
		TypeID:        4001,
		Runs:          10,
		ActivityMode:  "manufacturing",
		SystemID:      30000142,
		MaxDepth:      10,
		BlueprintCost: 1e9,
	}
	run := func(isBPO bool) *IndustryAnalysis {
		p := base
		p.BlueprintIsBPO = isBPO
		res, err := newAlignmentAnalyzer(t).Analyze(p, func(string) {})
		if err != nil {
			t.Fatalf("Analyze(isBPO=%v): %v", isBPO, err)
		}
		return res
	}
	bpo, bpc := run(true), run(false)
	if bpo.BlueprintCostIncluded != 0 {
		t.Errorf("BPO charged %v to the batch; want 0", bpo.BlueprintCostIncluded)
	}
	if bpc.BlueprintCostIncluded != 1e9 {
		t.Errorf("BPC charged %v; want the full 1e9", bpc.BlueprintCostIncluded)
	}
	if got := bpc.OptimalBuildCost - bpo.OptimalBuildCost; math.Abs(got-1e9) > 1 {
		t.Errorf("BPC optimal cost exceeds BPO's by %v; want 1e9", got)
	}
}

// Decryptor type IDs, as named in the SDE. Five of these were once shifted
// (Optimized Attainment carried Parity's ID, and so on), so a decryptor was
// priced and listed as a different one.
func TestDecryptorTypeIDsMatchSDE(t *testing.T) {
	want := map[string]int32{
		"accelerant": 34201, "attainment": 34202, "augmentation": 34203,
		"parity": 34204, "process": 34205, "symmetry": 34206,
		"optimizedAttainment": 34207, "optimizedAugmentation": 34208,
	}
	for _, d := range Decryptors {
		if d.Key == "none" {
			continue
		}
		if d.TypeID != want[d.Key] {
			t.Errorf("%s: TypeID %d, want %d", d.Key, d.TypeID, want[d.Key])
		}
	}
}
