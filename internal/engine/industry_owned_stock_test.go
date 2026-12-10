package engine

import (
	"testing"

	"eve-flipper/internal/esi"
)

func newOwnedStockTestAnalyzer() *IndustryAnalyzer {
	return &IndustryAnalyzer{
		SDE:           newTestIndustrySDE(),
		IndustryCache: esi.NewIndustryCache(),
		getAllAdjustedPrices: func(_ *esi.IndustryCache) (map[int32]float64, error) {
			return map[int32]float64{34: 1.0, 1001: 2.0, 1002: 3.0}, nil
		},
		getSystemCostIndex: func(_ *esi.IndustryCache, _ int32) (*esi.SystemCostIndices, error) {
			return &esi.SystemCostIndices{Manufacturing: 0.1}, nil
		},
		fetchMarketPricesFn: func(_ IndustryParams) (map[int32]float64, error) {
			return map[int32]float64{34: 1.0, 1000: 300.0, 1001: 20.0, 1002: 15.0}, nil
		},
	}
}

func analyzeWithStock(t *testing.T, stock map[int32]int64) *IndustryAnalysis {
	t.Helper()
	result, err := newOwnedStockTestAnalyzer().Analyze(IndustryParams{
		TypeID:     1000,
		Runs:       2,
		SystemID:   30000142,
		OwnedStock: stock,
	}, func(string) {})
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	return result
}

func childNode(t *testing.T, root *MaterialNode, typeID int32) *MaterialNode {
	t.Helper()
	for _, c := range root.Children {
		if c.TypeID == typeID {
			return c
		}
	}
	t.Fatalf("child %d missing", typeID)
	return nil
}

func stepFor(plan []IndustryActivityStep, productID int32) *IndustryActivityStep {
	for i := range plan {
		if plan[i].ProductTypeID == productID {
			return &plan[i]
		}
	}
	return nil
}

func flatQty(result *IndustryAnalysis, typeID int32) int32 {
	for _, m := range result.FlatMaterials {
		if m.TypeID == typeID {
			return m.Quantity
		}
	}
	return 0
}

// Without stock the fixture builds the component (20 units for 2 runs).
func TestAnalyze_OwnedStock_NoneBuildsComponent(t *testing.T) {
	result := analyzeWithStock(t, nil)
	if step := stepFor(result.ActivityPlan, 1001); step == nil || step.Runs != 20 {
		t.Fatalf("component step = %+v, want 20 runs", step)
	}
}

// Stock covering the whole need: no build step, and the component shows on
// the shopping list (where the coverage check marks it "in stock") instead
// of its raw materials.
func TestAnalyze_OwnedStock_FullyCoveredComponentIsNotBuilt(t *testing.T) {
	result := analyzeWithStock(t, map[int32]int64{1001: 500})
	node := childNode(t, result.MaterialTree, 1001)
	if !node.IsBase || node.ShouldBuild || node.StockUnits != 20 {
		t.Fatalf("component node = base %v build %v stock %d, want base, not built, stock 20", node.IsBase, node.ShouldBuild, node.StockUnits)
	}
	if step := stepFor(result.ActivityPlan, 1001); step != nil {
		t.Fatalf("component step present (%+v), want none", step)
	}
	if got := flatQty(result, 1001); got != 20 {
		t.Fatalf("flat 1001 = %d, want 20", got)
	}
	if got := flatQty(result, 34); got != 0 {
		t.Fatalf("flat tritanium = %d, want 0 (component not built)", got)
	}
}

// Stock covering part of the need: only the remainder is built, and the raw
// materials shrink to match.
func TestAnalyze_OwnedStock_PartlyCoveredBuildsRemainder(t *testing.T) {
	result := analyzeWithStock(t, map[int32]int64{1001: 8})
	node := childNode(t, result.MaterialTree, 1001)
	if node.Quantity != 20 || node.StockUnits != 8 || node.Runs != 12 || !node.ShouldBuild {
		t.Fatalf("component node = qty %d stock %d runs %d build %v, want 20/8/12/true", node.Quantity, node.StockUnits, node.Runs, node.ShouldBuild)
	}
	step := stepFor(result.ActivityPlan, 1001)
	if step == nil || step.Runs != 12 || step.OutputQuantity != 12 {
		t.Fatalf("component step = %+v, want 12 runs / 12 output", step)
	}
	if got := flatQty(result, 1001); got != 8 {
		t.Fatalf("flat 1001 = %d, want 8 (the stock part)", got)
	}
	if got := flatQty(result, 34); got != 36 {
		t.Fatalf("flat tritanium = %d, want 36 (12 runs × 3)", got)
	}
	if node.StockValue <= 0 {
		t.Fatalf("StockValue = %v, want > 0", node.StockValue)
	}
}

// The item being analyzed is never taken from stock — the user asked to
// build it.
func TestAnalyze_OwnedStock_RootIsAlwaysBuilt(t *testing.T) {
	result := analyzeWithStock(t, map[int32]int64{1000: 100})
	if result.MaterialTree.StockUnits != 0 || result.MaterialTree.Runs != 2 {
		t.Fatalf("root stock %d runs %d, want 0 / 2", result.MaterialTree.StockUnits, result.MaterialTree.Runs)
	}
}

// Stock resets between calls on the same analyzer.
func TestAnalyze_OwnedStock_ResetsBetweenCalls(t *testing.T) {
	a := newOwnedStockTestAnalyzer()
	params := IndustryParams{TypeID: 1000, Runs: 2, SystemID: 30000142, OwnedStock: map[int32]int64{1001: 20}}
	for i := 0; i < 2; i++ {
		result, err := a.Analyze(params, func(string) {})
		if err != nil {
			t.Fatal(err)
		}
		if node := childNode(t, result.MaterialTree, 1001); node.StockUnits != 20 {
			t.Fatalf("call %d: stock %d, want 20", i, node.StockUnits)
		}
	}
	if params.OwnedStock[1001] != 20 {
		t.Fatalf("caller's map mutated: %d", params.OwnedStock[1001])
	}
}
