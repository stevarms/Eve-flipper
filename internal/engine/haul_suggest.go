package engine

import (
	"math"
	"sort"

	"eve-flipper/internal/esi"
)

// haul_suggest.go — what to load for a trip between two markets, and whether
// the trip pays for the time it takes.
//
// Every unit is bought off the sell orders at the origin. At the destination it
// is either dropped on standing buy orders (paid on arrival) or listed. A
// listing is only worth what the item has really been trading for, and only as
// many units as a small share of the buyers there will take within the window:
// the best ask on a thin market is a wish, not a price.

const (
	// HaulBaitMultiple is how far above the destination's month average a buy
	// order may sit before it is treated as bait. Orders like that are placed
	// to sell you the item and then fail or vanish.
	HaulBaitMultiple = 1.5
	// HaulInstantMarginPct and HaulListMarginPct are the least each unit must
	// return. Listing needs more, because the price can move while it waits.
	HaulInstantMarginPct = 3.0
	HaulListMarginPct    = 10.0
	haulMinutesPerStop   = 5.0
	haulMinutesPerItem   = 1.0
)

// How a line is sold at the destination.
const (
	HaulSellInstant = "instant"
	HaulSellList    = "list"
)

// HaulItem is one type seen from both ends of a trip.
type HaulItem struct {
	TypeID   int32
	TypeName string
	UnitM3   float64
	Asks     []esi.MarketOrder // origin sell orders
	Bids     []esi.MarketOrder // destination buy orders
	DestAsk  float64           // cheapest sell order there now; 0 when none
	Avg30    float64           // traded average there, volume weighted
	Avg7     float64
	Daily    float64 // units traded there per day
}

// HaulOptions is the ship, the budget and the pilot's time.
type HaulOptions struct {
	Jumps            int
	MinutesPerJump   float64
	CargoM3          float64
	MaxCapital       float64
	SalesTaxPercent  float64
	BrokerFeePercent float64
	SellDays         float64 // longest a listed stack should take to sell
	MarketShare      float64
	MinLineProfit    float64 // an item earning less than this is not worth the clicks
}

// HaulLine is one item to buy and how to sell it.
type HaulLine struct {
	TypeID       int32   `json:"type_id"`
	TypeName     string  `json:"type_name"`
	Qty          int64   `json:"qty"`
	Sell         string  `json:"sell"`
	BuyCost      float64 `json:"buy_cost"`
	MaxBuyPrice  float64 `json:"max_buy_price"`  // do not pay more than this
	MinSellPrice float64 `json:"min_sell_price"` // before fees; the worst unit of the plan
	Profit       float64 `json:"profit"`
	ReturnPct    float64 `json:"return_pct"`
	M3           float64 `json:"m3"`
	SellDays     float64 `json:"sell_days"`
	Buyers       int     `json:"buyers"` // buy orders used, for an instant line
}

// HaulTrip is one loaded ship.
type HaulTrip struct {
	Lines         []HaulLine `json:"lines"`
	Jumps         int        `json:"jumps"`
	Minutes       float64    `json:"minutes"`
	BuyCost       float64    `json:"buy_cost"`
	Profit        float64    `json:"profit"`
	InstantProfit float64    `json:"instant_profit"` // earned on arrival
	M3            float64    `json:"m3"`
	ISKPerHour    float64    `json:"isk_per_hour"`
	SellDays      float64    `json:"sell_days"` // the slowest listed line
	BaitSkipped   int        `json:"bait_skipped"`
}

type haulFragment struct {
	item  int
	mode  string
	qty   int64
	buy   float64
	sell  float64 // before fees
	net   float64
	order int64
}

type haulLevel struct {
	price float64
	qty   int64
	order int64
}

func haulLevels(orders []esi.MarketOrder, buy bool) []haulLevel {
	out := make([]haulLevel, 0, len(orders))
	for _, o := range orders {
		// A minimum volume is how the classic trap is built: the order only
		// takes more units than anyone can deliver.
		if o.IsBuyOrder != buy || o.Price <= 0 || o.VolumeRemain <= 0 || (buy && o.MinVolume > 1) {
			continue
		}
		out = append(out, haulLevel{o.Price, int64(o.VolumeRemain), o.OrderID})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if buy {
			return out[i].price > out[j].price
		}
		return out[i].price < out[j].price
	})
	return out
}

// HaulListPrice is what a unit can be expected to sell for if listed: the
// lowest of the month's average, the last week's and today's cheapest ask.
func HaulListPrice(it HaulItem) float64 {
	price := it.Avg30
	if it.Avg7 > 0 {
		price = math.Min(price, it.Avg7)
	}
	if it.DestAsk > 0 {
		price = math.Min(price, it.DestAsk)
	}
	return price
}

// haulFragments pairs the origin's asks with the ways to sell at the
// destination, cheapest ask first. bait counts buy orders ignored as bait.
func haulFragments(idx int, it HaulItem, opts HaulOptions) (out []haulFragment, bait int) {
	if it.UnitM3 <= 0 || it.Avg30 <= 0 {
		// No trade history at the destination: nothing says what a unit is
		// worth there, or that the bid is real.
		return nil, 0
	}
	asks := haulLevels(it.Asks, false)
	bids := haulLevels(it.Bids, true)
	kept := bids[:0]
	for _, b := range bids {
		if b.price > it.Avg30*HaulBaitMultiple {
			bait++
			continue
		}
		kept = append(kept, b)
	}
	bids = kept

	instantMult := 1 - opts.SalesTaxPercent/100
	listMult := 1 - (opts.SalesTaxPercent+opts.BrokerFeePercent)/100

	a, b := 0, 0
	for a < len(asks) && b < len(bids) {
		net := bids[b].price * instantMult
		if net < asks[a].price*(1+HaulInstantMarginPct/100) {
			break
		}
		n := min(asks[a].qty, bids[b].qty)
		out = append(out, haulFragment{idx, HaulSellInstant, n, asks[a].price, bids[b].price, net, bids[b].order})
		asks[a].qty -= n
		bids[b].qty -= n
		if asks[a].qty == 0 {
			a++
		}
		if bids[b].qty == 0 {
			b++
		}
	}

	price := HaulListPrice(it)
	net := price * listMult
	left := int64(it.Daily * opts.MarketShare * opts.SellDays)
	for ; a < len(asks) && left > 0; a++ {
		if net < asks[a].price*(1+HaulListMarginPct/100) {
			break
		}
		n := min(asks[a].qty, left)
		out = append(out, haulFragment{idx, HaulSellList, n, asks[a].price, price, net, 0})
		left -= n
	}
	return out, bait
}

// PlanHaul fills one ship. Units are loaded in order of profit against how much
// of the hold and of the budget they use, which is the usual way to fill two
// limits at once.
func PlanHaul(items []HaulItem, opts HaulOptions) HaulTrip {
	if opts.MarketShare <= 0 {
		opts.MarketShare = BuildSuggestMarketShare
	}
	trip := HaulTrip{Lines: []HaulLine{}, Jumps: opts.Jumps}
	if opts.CargoM3 <= 0 || opts.MaxCapital <= 0 {
		return trip
	}

	var frags []haulFragment
	for i, it := range items {
		f, bait := haulFragments(i, it, opts)
		trip.BaitSkipped += bait
		var profit float64
		for _, x := range f {
			profit += (x.net - x.buy) * float64(x.qty)
		}
		if profit >= opts.MinLineProfit {
			frags = append(frags, f...)
		}
	}
	density := func(f haulFragment) float64 {
		return (f.net - f.buy) / (items[f.item].UnitM3/opts.CargoM3 + f.buy/opts.MaxCapital)
	}
	sort.SliceStable(frags, func(i, j int) bool { return density(frags[i]) > density(frags[j]) })

	// Filling can leave an item with too few units to bother with. Drop those
	// and fill again, so their room goes to something better.
	dropped := map[int]bool{}
	for {
		lines, small := loadHaul(items, frags, dropped, opts)
		if len(small) == 0 {
			trip.Lines = lines
			break
		}
		for _, i := range small {
			dropped[i] = true
		}
	}

	for _, l := range trip.Lines {
		trip.BuyCost += l.BuyCost
		trip.Profit += l.Profit
		trip.M3 += l.M3
		if l.Sell == HaulSellInstant {
			trip.InstantProfit += l.Profit
		}
		trip.SellDays = math.Max(trip.SellDays, l.SellDays)
	}
	trip.Minutes = float64(opts.Jumps)*opts.MinutesPerJump + 2*haulMinutesPerStop + float64(len(trip.Lines))*haulMinutesPerItem
	if trip.Minutes > 0 {
		trip.ISKPerHour = trip.Profit / (trip.Minutes / 60)
	}
	return trip
}

// loadHaul fills the hold once and returns the lines, plus the items that ended
// up earning less than a line is worth.
func loadHaul(items []HaulItem, frags []haulFragment, dropped map[int]bool, opts HaulOptions) ([]HaulLine, []int) {
	type key struct {
		item int
		mode string
	}
	lines := map[key]*HaulLine{}
	buyers := map[key]map[int64]bool{}
	profit := map[int]float64{}
	cargo, capital := opts.CargoM3, opts.MaxCapital
	for _, f := range frags {
		if dropped[f.item] {
			continue
		}
		it := items[f.item]
		n := min(f.qty, int64(cargo/it.UnitM3), int64(capital/f.buy))
		if n <= 0 {
			continue
		}
		q := float64(n)
		cargo -= q * it.UnitM3
		capital -= q * f.buy
		k := key{f.item, f.mode}
		l := lines[k]
		if l == nil {
			l = &HaulLine{TypeID: it.TypeID, TypeName: it.TypeName, Sell: f.mode, MinSellPrice: f.sell}
			lines[k] = l
			buyers[k] = map[int64]bool{}
		}
		l.Qty += n
		l.BuyCost += q * f.buy
		l.Profit += q * (f.net - f.buy)
		l.M3 += q * it.UnitM3
		l.MaxBuyPrice = math.Max(l.MaxBuyPrice, f.buy)
		l.MinSellPrice = math.Min(l.MinSellPrice, f.sell)
		if f.mode == HaulSellInstant {
			buyers[k][f.order] = true
		}
		profit[f.item] += q * (f.net - f.buy)
	}
	var small []int
	for i, p := range profit {
		if p < opts.MinLineProfit {
			small = append(small, i)
		}
	}
	out := make([]HaulLine, 0, len(lines))
	for k, l := range lines {
		l.ReturnPct = l.Profit / l.BuyCost * 100
		if k.mode == HaulSellList {
			l.SellDays = float64(l.Qty) / (items[k.item].Daily * opts.MarketShare)
		}
		l.Buyers = len(buyers[k])
		out = append(out, *l)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Profit != out[j].Profit {
			return out[i].Profit > out[j].Profit
		}
		return out[i].TypeID < out[j].TypeID
	})
	return out, small
}

// RoughHaulPotential ranks a type before its history is known, so only the
// promising ones cost a request. The gain per unit is capped, because without
// history a huge gap is far more often a silly ask than a bargain.
func RoughHaulPotential(it HaulItem, opts HaulOptions) float64 {
	asks := haulLevels(it.Asks, false)
	if len(asks) == 0 || it.UnitM3 <= 0 {
		return 0
	}
	buy := asks[0].price
	net := it.DestAsk * (1 - (opts.SalesTaxPercent+opts.BrokerFeePercent)/100)
	if bids := haulLevels(it.Bids, true); len(bids) > 0 {
		net = math.Max(net, bids[0].price*(1-opts.SalesTaxPercent/100))
	}
	gain := math.Min(net-buy, buy*0.5)
	if gain <= buy*HaulInstantMarginPct/100 {
		return 0
	}
	var units float64
	for _, l := range asks {
		if l.price > buy+gain {
			break
		}
		units += float64(l.qty)
	}
	units = math.Min(units, math.Min(opts.CargoM3/it.UnitM3, opts.MaxCapital/buy))
	return gain * units
}
