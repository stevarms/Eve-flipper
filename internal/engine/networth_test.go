package engine

import (
	"math"
	"testing"
)

func nwApprox(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestComputeNetWorth(t *testing.T) {
	average := map[int32]float64{34: 5, 587: 1000, 999: 0}
	adjusted := map[int32]float64{35: 10, 587: 900, 690: 50000}
	inputs := []NetWorthHolderInput{
		{
			Kind: "character", ID: 1, Name: "Alt", Included: true, WalletISK: 100,
			Assets: []NetWorthAssetLine{
				{TypeID: 34, Quantity: 10},                        // 10 * 5 (average)
				{TypeID: 35, Quantity: 3},                         // 3 * 10 (adjusted fallback)
				{TypeID: 587, Quantity: -1, IsSingleton: true},    // assembled ship, 1 * 1000
				{TypeID: 690, Quantity: -2, IsSingleton: true},    // blueprint copy: not valued
				{TypeID: 690, Quantity: 1, IsBlueprintCopy: true}, // also a copy
				{TypeID: 999, Quantity: 5},                        // no price anywhere
			},
			Orders: []NetWorthOrderLine{
				{TypeID: 34, Price: 6, VolumeRemain: 100},                                // sell: 600
				{TypeID: 35, Price: 10, VolumeRemain: 50, IsBuyOrder: true, Escrow: 125}, // buy: escrow only
			},
		},
		{Kind: "corporation", ID: 98000001, Name: "Excluded Corp", Included: false, WalletISK: 1e9},
		{Kind: "corporation", ID: 98000002, Name: "Home Corp", Included: true, WalletISK: 5000,
			Assets: []NetWorthAssetLine{{TypeID: 34, Quantity: 2}}},
	}

	nw := ComputeNetWorth(inputs, average, adjusted, map[int32]string{587: "Rifter"}, 10)

	alt := nw.Holders[0]
	if alt.Name != "Alt" || !nwApprox(alt.AssetsISK, 50+30+1000) || !nwApprox(alt.SellOrdersISK, 600) || !nwApprox(alt.BuyEscrowISK, 125) {
		t.Fatalf("character valued wrong: %+v", alt)
	}
	if alt.PricedTypes != 3 || alt.UnpricedTypes != 1 {
		t.Fatalf("priced/unpriced = %d/%d, want 3/1", alt.PricedTypes, alt.UnpricedTypes)
	}
	wantAlt := 100.0 + 1080 + 600 + 125
	if !nwApprox(alt.TotalISK, wantAlt) {
		t.Fatalf("alt total = %v, want %v", alt.TotalISK, wantAlt)
	}
	// Corporations follow characters, largest first, excluded ones still listed.
	if nw.Holders[1].Name != "Excluded Corp" || nw.Holders[2].Name != "Home Corp" {
		t.Fatalf("holder order: %+v", nw.Holders)
	}
	want := wantAlt + 5000 + 10
	if !nwApprox(nw.TotalISK, want) {
		t.Fatalf("total = %v, want %v (excluded corp must not count)", nw.TotalISK, want)
	}
	b := nw.Breakdown
	if !nwApprox(b.WalletsISK+b.AssetsISK+b.SellOrdersISK+b.BuyEscrowISK, nw.TotalISK) {
		t.Fatalf("breakdown %+v does not add up to %v", b, nw.TotalISK)
	}
	if len(nw.TopAssets) == 0 || nw.TopAssets[0].TypeName != "Rifter" || nw.TopAssets[0].ValueISK != 1000 {
		t.Fatalf("top assets = %+v", nw.TopAssets)
	}
	if nw.TopAssets[1].TypeID != 34 || nw.TopAssets[1].Quantity != 12 {
		t.Fatalf("type 34 should merge across included holders: %+v", nw.TopAssets[1])
	}
}
