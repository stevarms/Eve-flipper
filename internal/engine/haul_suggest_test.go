package engine

import (
	"testing"

	"eve-flipper/internal/esi"
)

func ask(price float64, qty int32) esi.MarketOrder {
	return esi.MarketOrder{Price: price, VolumeRemain: qty, MinVolume: 1}
}

func bid(id int64, price float64, qty int32) esi.MarketOrder {
	return esi.MarketOrder{OrderID: id, Price: price, VolumeRemain: qty, MinVolume: 1, IsBuyOrder: true}
}

func haulOpts() HaulOptions {
	return HaulOptions{Jumps: 10, MinutesPerJump: 2, CargoM3: 1000, MaxCapital: 1e6, SellDays: 7, MarketShare: 0.1}
}

func TestPlanHaulSplitsInstantAndListed(t *testing.T) {
	it := HaulItem{TypeID: 1, UnitM3: 1, Asks: []esi.MarketOrder{ask(100, 500)},
		Bids: []esi.MarketOrder{bid(1, 150, 40), bid(2, 140, 10)}, DestAsk: 200, Avg30: 180, Avg7: 160, Daily: 100}
	trip := PlanHaul([]HaulItem{it}, haulOpts())
	if len(trip.Lines) != 2 {
		t.Fatalf("lines: %+v", trip.Lines)
	}
	list, instant := trip.Lines[0], trip.Lines[1]
	if instant.Sell != HaulSellInstant || instant.Qty != 50 || instant.Buyers != 2 || instant.MinSellPrice != 140 {
		t.Errorf("instant: %+v", instant)
	}
	// A tenth of 100 a day for a week, at the falling week's price.
	if list.Sell != HaulSellList || list.Qty != 70 || list.MinSellPrice != 160 {
		t.Errorf("listed: %+v", list)
	}
	wantNum(t, "listed days", list.SellDays, 7)
	wantNum(t, "profit", trip.Profit, 40*50+10*40+70*60)
	wantNum(t, "paid on arrival", trip.InstantProfit, 40*50+10*40)
	wantNum(t, "minutes", trip.Minutes, 20+10+2)
	wantNum(t, "isk per hour", trip.ISKPerHour, trip.Profit/32*60)
}

func TestPlanHaulIgnoresTraps(t *testing.T) {
	base := HaulItem{TypeID: 1, UnitM3: 1, Asks: []esi.MarketOrder{ask(100, 500)}, Avg30: 100, Daily: 100}
	bait := base
	bait.Bids = []esi.MarketOrder{bid(1, 1000, 10)}
	trip := PlanHaul([]HaulItem{bait}, haulOpts())
	if len(trip.Lines) != 0 || trip.BaitSkipped != 1 {
		t.Errorf("a buy order at ten times the going rate was used: %+v", trip)
	}
	minVol := base
	minVol.Bids = []esi.MarketOrder{{Price: 140, VolumeRemain: 1000, MinVolume: 1000, IsBuyOrder: true}}
	if got := PlanHaul([]HaulItem{minVol}, haulOpts()); len(got.Lines) != 0 {
		t.Errorf("an order with a minimum volume was used: %+v", got.Lines)
	}
	moon := base
	moon.DestAsk = 5000
	if got := PlanHaul([]HaulItem{moon}, haulOpts()); len(got.Lines) != 0 {
		t.Errorf("a lone high ask was believed: %+v", got.Lines)
	}
	unknown := base
	unknown.Avg30, unknown.DestAsk = 0, 300
	if got := PlanHaul([]HaulItem{unknown}, haulOpts()); len(got.Lines) != 0 {
		t.Errorf("an item that never trades there was picked: %+v", got.Lines)
	}
}

func TestPlanHaulRespectsHoldAndBudget(t *testing.T) {
	small := HaulItem{TypeID: 1, UnitM3: 1, Asks: []esi.MarketOrder{ask(1000, 1000)}, Bids: []esi.MarketOrder{bid(1, 1500, 1000)}, Avg30: 1500, Daily: 1e4}
	bulky := HaulItem{TypeID: 2, UnitM3: 100, Asks: []esi.MarketOrder{ask(1000, 1000)}, Bids: []esi.MarketOrder{bid(2, 1500, 1000)}, Avg30: 1500, Daily: 1e4}
	opts := haulOpts()
	opts.MaxCapital = 500_000
	trip := PlanHaul([]HaulItem{bulky, small}, opts)
	if trip.M3 > opts.CargoM3 || trip.BuyCost > opts.MaxCapital {
		t.Fatalf("over the limits: %+v", trip)
	}
	if trip.Lines[0].TypeID != 1 || trip.Lines[0].Qty != 500 {
		t.Errorf("the compact item should use the whole budget: %+v", trip.Lines)
	}
}

// Room taken by an item that ends up too small goes to the others.
func TestPlanHaulDropsLinesNotWorthTheClicks(t *testing.T) {
	good := HaulItem{TypeID: 1, UnitM3: 1, Asks: []esi.MarketOrder{ask(100, 5000)}, Bids: []esi.MarketOrder{bid(1, 130, 5000)}, Avg30: 130, Daily: 1e4}
	tiny := HaulItem{TypeID: 2, UnitM3: 1, Asks: []esi.MarketOrder{ask(100, 10)}, Bids: []esi.MarketOrder{bid(2, 140, 10)}, Avg30: 140, Daily: 1e4}
	opts := haulOpts()
	opts.MinLineProfit = 1000
	trip := PlanHaul([]HaulItem{tiny, good}, opts)
	if len(trip.Lines) != 1 || trip.Lines[0].TypeID != 1 || trip.Lines[0].Qty != 1000 {
		t.Errorf("lines: %+v", trip.Lines)
	}
}

func TestRoughHaulPotentialCapsSillyAsks(t *testing.T) {
	it := HaulItem{UnitM3: 1, Asks: []esi.MarketOrder{ask(100, 10)}, DestAsk: 1e6}
	wantNum(t, "capped", RoughHaulPotential(it, haulOpts()), 500)
	it.DestAsk = 101
	wantNum(t, "thin", RoughHaulPotential(it, haulOpts()), 0)
}
