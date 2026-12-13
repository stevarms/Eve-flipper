package api

import (
	"testing"

	"eve-flipper/internal/engine"
)

func TestAddUntrackedStockCountsListedAndHangarExtras(t *testing.T) {
	holdings := []engine.CapitalHolding{{
		TypeID: 1, TypeName: "Praxis", Qty: 5, TradeableQty: 5,
		MarketPrice: 200, MarketValue: 1000, NetProceeds: 900, ListedQty: 15,
		Locations: []engine.CapitalLocation{{Qty: 5, LocationName: "Jita"}},
	}}
	orders := []engine.OrderDeskOrder{
		{TypeID: 1, TypeName: "Praxis", VolumeRemain: 15, Notional: 3000, NetNotional: 2700},
		{TypeID: 2, TypeName: "Rifter", VolumeRemain: 4, Notional: 400, NetNotional: 360},
		{TypeID: 3, TypeName: "Tritanium", VolumeRemain: 10, IsBuyOrder: true, Notional: 50},
	}
	var sells []engine.OrderDeskOrder
	for _, o := range orders {
		if !o.IsBuyOrder {
			sells = append(sells, o)
		}
	}
	got := addUntrackedStock(holdings, sells)
	if len(got) != 2 {
		t.Fatalf("rows = %d, want Praxis plus an orphan Rifter row", len(got))
	}
	p := got[0]
	if p.Qty != 20 || p.UntrackedQty != 15 {
		t.Fatalf("praxis qty %d untracked %d", p.Qty, p.UntrackedQty)
	}
	if p.MarketValue != 4000 || p.NetProceeds != 3600 {
		t.Fatalf("praxis value %v net %v", p.MarketValue, p.NetProceeds)
	}
	r := got[1]
	if r.TypeID != 2 || r.Qty != 4 || r.UntrackedQty != 4 || r.NetProceeds != 360 || r.MarketPrice != 100 {
		t.Fatalf("orphan row %+v", r)
	}
}

func TestAddUntrackedStockLeavesMatchedRowsAlone(t *testing.T) {
	holdings := []engine.CapitalHolding{
		{TypeID: 1, Qty: 3, MarketPrice: 10, MarketValue: 30, NetProceeds: 27, ListedQty: 1,
			Locations: []engine.CapitalLocation{{Qty: 2}}},
	}
	got := addUntrackedStock(holdings, nil)
	if got[0].Qty != 3 || got[0].UntrackedQty != 0 {
		t.Fatalf("row changed: %+v", got[0])
	}
}
