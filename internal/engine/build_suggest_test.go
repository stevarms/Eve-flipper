package engine

import (
	"math"
	"testing"
)

func flatQuote(prices map[int32]float64, depth int64) BuildQuote {
	return func(typeID int32, qty int64) (float64, int64) {
		p := prices[typeID]
		if p <= 0 {
			return 0, 0
		}
		n := min(qty, depth)
		return p * float64(n), n
	}
}

func buildCand(key string, product int32, units int64, netUnit float64, mats ...BuildMaterialNeed) BuildCandidate {
	return BuildCandidate{
		Key: key, ProductTypeID: product, Runs: units, Units: units,
		NetUnitRevenue: netUnit, DailyVolume: 100, JobSeconds: 86400, Materials: mats,
	}
}

func wantNum(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-6 {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

func TestSizeBuildRuns(t *testing.T) {
	base := BuildSizeInput{UnitsPerRun: 1, UnitCost: 10, SecondsPerRun: 100, DailyVolume: 100}
	for _, tc := range []struct {
		name string
		mod  func(*BuildSizeInput)
		want int64
	}{
		{"two weeks at a tenth of demand", func(*BuildSizeInput) {}, 140},
		{"capital cap", func(in *BuildSizeInput) { in.MaxCapital = 500 }, 50},
		{"job time cap", func(in *BuildSizeInput) { in.SecondsPerRun = 86400; in.MaxJobDays = 7 }, 7},
		{"copies on hand", func(in *BuildSizeInput) { in.MaxRuns = 12 }, 12},
		{"whole invented copies", func(in *BuildSizeInput) { in.RunStep = 100 }, 100},
		{"one slow unit is still allowed", func(in *BuildSizeInput) { in.DailyVolume = 0.5 }, 1},
		{"a unit that takes months is not", func(in *BuildSizeInput) { in.DailyVolume = 0.1 }, 0},
		{"unsold units use up the window", func(in *BuildSizeInput) { in.OnHand = 100 }, 40},
		{"already a month of stock", func(in *BuildSizeInput) { in.OnHand = 300 }, 0},
		{"no demand", func(in *BuildSizeInput) { in.DailyVolume = 0 }, 0},
		{"one unit over the capital cap", func(in *BuildSizeInput) { in.MaxCapital = 5 }, 0},
	} {
		in := base
		tc.mod(&in)
		if got := SizeBuildRuns(in); got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, got, tc.want)
		}
	}
}

// Owning the materials lowers the cash needed, never the cost.
func TestSuggestBuildsOwnedMaterialsAreNotFree(t *testing.T) {
	mat := BuildMaterialNeed{TypeID: 34, Qty: 100, UnitVolume: 1, UnitValue: 10}
	opts := BuildSuggestOptions{Hub: flatQuote(map[int32]float64{34: 10}, 1e9)}
	c := buildCand("a", 1, 10, 200, mat)

	bare := SuggestBuilds([]BuildCandidate{c}, nil, opts)
	owned := SuggestBuilds([]BuildCandidate{c}, map[int32]BuildStock{34: {Near: 100}}, opts)
	if len(bare) != 1 || len(owned) != 1 {
		t.Fatalf("got %d and %d suggestions", len(bare), len(owned))
	}
	wantNum(t, "profit without stock", bare[0].Profit, 1000)
	wantNum(t, "profit with stock", owned[0].Profit, 1000)
	wantNum(t, "cash without stock", bare[0].CashNeeded, 1000)
	wantNum(t, "cash with stock", owned[0].CashNeeded, 0)
	wantNum(t, "owned pct", owned[0].OwnedPct, 100)
	if !owned[0].ReadyNow || bare[0].ReadyNow {
		t.Error("ready_now should follow what is left to buy")
	}
}

// Each line goes to whichever market is cheaper once hauling is paid.
func TestSuggestBuildsPicksCheaperMarketPerLine(t *testing.T) {
	c := buildCand("a", 1, 10, 1000,
		BuildMaterialNeed{TypeID: 34, TypeName: "bulky", Qty: 100, UnitVolume: 5, UnitValue: 10},
		BuildMaterialNeed{TypeID: 35, TypeName: "dense", Qty: 100, UnitVolume: 0.01, UnitValue: 10},
	)
	c.ProductUnitVol = 2
	opts := BuildSuggestOptions{
		Near:     flatQuote(map[int32]float64{34: 15, 35: 15}, 1e9),
		Hub:      flatQuote(map[int32]float64{34: 10, 35: 10}, 1e9),
		HubJumps: 10, HaulISKPerM3Jump: 0.2,
	}
	got := SuggestBuilds([]BuildCandidate{c}, nil, opts)
	if len(got) != 1 {
		t.Fatalf("got %d suggestions", len(got))
	}
	src := map[int32]string{}
	for _, m := range got[0].Materials {
		src[m.TypeID] = m.Source
	}
	// Bulky costs 10 + 5 m³ × 10 jumps × 0.2 = 20 delivered against 15 near.
	if src[34] != BuildSourceNear || src[35] != BuildSourceHub {
		t.Errorf("sources = %v", src)
	}
	wantNum(t, "hub trip saving", got[0].HubTripSaves, 1500-(1000+1*2))
	wantNum(t, "haul", got[0].HaulCost, 2+20*2)
	wantNum(t, "profit", got[0].Profit, 10000-1500-1000-42)
	wantNum(t, "profit all near", got[0].ProfitAllNear, 10000-3000-40)
	wantNum(t, "profit all hub", got[0].ProfitAllHub, 10000-2000-1002-40)
	if got[0].Profit < got[0].ProfitAllNear || got[0].Profit < got[0].ProfitAllHub {
		t.Error("the mixed plan must be at least as good as either single market")
	}
}

// The same pile of minerals must not back two suggestions.
func TestSuggestBuildsHandsOutStockOnce(t *testing.T) {
	mat := BuildMaterialNeed{TypeID: 34, Qty: 100, UnitValue: 10}
	opts := BuildSuggestOptions{Hub: flatQuote(map[int32]float64{34: 10}, 1e9)}
	got := SuggestBuilds([]BuildCandidate{
		buildCand("worse", 1, 10, 200, mat),
		buildCand("better", 2, 10, 300, mat),
	}, map[int32]BuildStock{34: {Near: 90, Far: 60}}, opts)
	if len(got) != 2 || got[0].Key != "better" {
		t.Fatalf("got %+v", got)
	}
	first, second := got[0].Materials[0], got[1].Materials[0]
	if first.FromStock != 100 || first.StockFar != 10 {
		t.Errorf("first took %d (%d far), want 100 (10 far)", first.FromStock, first.StockFar)
	}
	if second.FromStock != 50 || second.ToBuy != 50 {
		t.Errorf("second took %d and buys %d, want 50 and 50", second.FromStock, second.ToBuy)
	}
}

func TestSuggestBuildsDrops(t *testing.T) {
	mat := BuildMaterialNeed{TypeID: 34, Qty: 100, UnitValue: 10}
	opts := BuildSuggestOptions{Hub: flatQuote(map[int32]float64{34: 10}, 1e9)}
	thin := opts
	thin.Hub = flatQuote(map[int32]float64{34: 10}, 50)
	if got := SuggestBuilds([]BuildCandidate{buildCand("loss", 1, 10, 90, mat)}, nil, opts); len(got) != 0 {
		t.Error("a losing batch was suggested")
	}
	if got := SuggestBuilds([]BuildCandidate{buildCand("slim", 1, 10, 102, mat)}, nil, opts); len(got) != 0 {
		t.Error("a 2% batch was suggested")
	}
	if got := SuggestBuilds([]BuildCandidate{buildCand("short", 1, 10, 500, mat)}, nil, thin); len(got) != 0 {
		t.Error("a batch whose materials cannot be bought was suggested")
	}
	two := []BuildCandidate{buildCand("bpo", 1, 10, 500, mat), buildCand("bpc", 1, 5, 500, mat)}
	if got := SuggestBuilds(two, nil, opts); len(got) != 1 {
		t.Errorf("same product suggested %d times", len(got))
	}
}
