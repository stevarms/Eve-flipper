package engine

import (
	"math"
	"sort"
)

// build_suggest.go — which batches are worth starting from the blueprints and
// materials already owned.
//
// The blueprint scanner answers "what is this blueprint worth?" one row at a
// time and prices every material at one market. Three things it cannot say are
// what this file adds: how big a batch the market will absorb before ISK gets
// stuck, how much of the bill is already in the hangar, and whether the rest is
// cheaper bought near the build system or hauled in from the hub.
//
// Two choices keep the answers honest. Materials on hand are charged at what
// they would sell for, so owning them lowers the cash a batch needs but never
// inflates its profit. And owned units are handed out once: suggestions are
// allocated best first, and a later one only sees the stock that is left.

const (
	// BuildSuggestMarketShare is the slice of daily demand one seller can
	// expect to take without cutting the price.
	BuildSuggestMarketShare = 0.10
	// BuildSuggestSellDays is how much demand a suggested batch is sized to.
	BuildSuggestSellDays = 14.0
	// BuildSuggestMaxSellDays rejects a product whose smallest possible batch
	// still takes longer than this to sell.
	BuildSuggestMaxSellDays = 30.0
	// BuildSuggestMinReturnPct is the least a batch must return on its full
	// cost to be worth the clicks and the price risk.
	BuildSuggestMinReturnPct = 5.0
)

// BuildSizeInput is what limits the size of a batch.
type BuildSizeInput struct {
	UnitsPerRun   int64
	UnitCost      float64
	SecondsPerRun float64
	DailyVolume   float64
	// RunStep is the runs one blueprint copy carries when copies are used
	// whole (invention). Zero or one means any number of runs.
	RunStep int64
	// MaxRuns is the runs left on owned copies; zero means unlimited.
	MaxRuns int64
	// OnHand is units of the product already waiting to sell or being built.
	// They sell first, so they use up part of the window.
	OnHand      float64
	SellDays    float64
	MarketShare float64
	MaxCapital  float64
	MaxJobDays  float64
}

// SizeBuildRuns picks how many runs to suggest: enough to sell within the
// target window, no more than the capital, job time and blueprint copies allow.
// Zero means there is no sensible batch.
func SizeBuildRuns(in BuildSizeInput) int64 {
	if in.UnitsPerRun <= 0 || in.DailyVolume <= 0 {
		return 0
	}
	share := in.MarketShare
	if share <= 0 {
		share = BuildSuggestMarketShare
	}
	days := in.SellDays
	if days <= 0 {
		days = BuildSuggestSellDays
	}
	step := in.RunStep
	if step < 1 {
		step = 1
	}
	perDay := in.DailyVolume * share
	runs := math.Max(perDay*days-in.OnHand, 0) / float64(in.UnitsPerRun)
	if in.MaxCapital > 0 && in.UnitCost > 0 {
		runs = math.Min(runs, in.MaxCapital/(in.UnitCost*float64(in.UnitsPerRun)))
	}
	if in.MaxJobDays > 0 && in.SecondsPerRun > 0 {
		runs = math.Min(runs, in.MaxJobDays*86400/in.SecondsPerRun)
	}
	if in.MaxRuns > 0 {
		runs = math.Min(runs, float64(in.MaxRuns))
	}
	n := int64(math.Min(runs, math.MaxInt32)) / step * step
	if n > 0 {
		return n
	}
	// The window does not fit even one step. One step may still be fine when
	// it is only slightly slow to sell; anything slower is ISK in a hangar.
	units := float64(step * in.UnitsPerRun)
	if (units+in.OnHand)/perDay > BuildSuggestMaxSellDays {
		return 0
	}
	if in.MaxRuns > 0 && step > in.MaxRuns {
		return 0
	}
	if in.MaxCapital > 0 && in.UnitCost*units > in.MaxCapital {
		return 0
	}
	return step
}

// BuildMaterialNeed is one line of a batch's material bill.
type BuildMaterialNeed struct {
	TypeID     int32
	TypeName   string
	Qty        int64
	UnitVolume float64
	// UnitValue is what one unit is worth at the hub. Owned units are charged
	// at this, because using them means not selling them.
	UnitValue float64
}

// BuildCandidate is one batch at one size, before stock is applied.
type BuildCandidate struct {
	Key            string
	ProductTypeID  int32
	Runs           int64
	Units          int64
	ProductUnitVol float64
	NetUnitRevenue float64 // after sales tax and broker fee
	OtherCost      float64 // job fees and invention
	DailyVolume    float64
	JobSeconds     float64
	// OnHand is units of the product already stocked, listed or in production.
	OnHand    int64
	Materials []BuildMaterialNeed
}

// BuildStock is owned units of one type, split by whether they already sit
// near the build system or would have to be fetched.
type BuildStock struct {
	Near int64
	Far  int64
}

// BuildQuote prices qty units of a type off a sell book. Filled is how many
// units the book could supply.
type BuildQuote func(typeID int32, qty int64) (cost float64, filled int64)

// BuildSuggestOptions is the market around the build system.
type BuildSuggestOptions struct {
	Near BuildQuote
	Hub  BuildQuote
	// HubJumps is the trip from the hub to the build system, HaulISKPerM3Jump
	// what a m³ costs to move one jump. The finished product makes the same
	// trip back, since it is sold at the hub.
	HubJumps         int
	HaulISKPerM3Jump float64
	MarketShare      float64
	MinReturnPct     float64
	Limit            int
}

// Where a material line comes from.
const (
	BuildSourceStock = "stock"
	BuildSourceNear  = "near"
	BuildSourceHub   = "hub"
)

// BuildSourcing is one material of a suggestion and where to get it.
type BuildSourcing struct {
	TypeID     int32   `json:"type_id"`
	TypeName   string  `json:"type_name"`
	Qty        int64   `json:"qty"`
	FromStock  int64   `json:"from_stock"`
	StockFar   int64   `json:"stock_far"` // part of from_stock that is not near the build system
	ToBuy      int64   `json:"to_buy"`
	Source     string  `json:"source"` // where to_buy comes from
	BuyCost    float64 `json:"buy_cost"`
	NearCost   float64 `json:"near_cost"` // 0 when the near market cannot fill it
	HubCost    float64 `json:"hub_cost"`  // delivered, hauling included; 0 when it cannot
	VolumeM3   float64 `json:"volume_m3"`
	StockValue float64 `json:"stock_value"`
}

// BuildSuggestion is one batch worth starting.
type BuildSuggestion struct {
	Key           string `json:"key"`
	ProductTypeID int32  `json:"product_type_id"`
	Runs          int64  `json:"runs"`
	Units         int64  `json:"units"`

	Revenue    float64 `json:"revenue"`
	TotalCost  float64 `json:"total_cost"`  // cash plus owned materials at market value
	CashNeeded float64 `json:"cash_needed"` // what still has to be spent
	StockValue float64 `json:"stock_value"` // owned materials used, at market value
	OtherCost  float64 `json:"other_cost"`  // job fees and invention
	HaulCost   float64 `json:"haul_cost"`   // materials in and product out
	Profit     float64 `json:"profit"`
	ReturnPct  float64 `json:"return_pct"`

	OwnedPct float64 `json:"owned_pct"` // share of the material bill, by value, on hand
	ReadyNow bool    `json:"ready_now"` // nothing left to buy

	// The two pure shopping plans, for "is the trip to the hub worth it?".
	// A plan that cannot supply everything is reported as not possible.
	ProfitAllNear   float64 `json:"profit_all_near"`
	AllNearPossible bool    `json:"all_near_possible"`
	ProfitAllHub    float64 `json:"profit_all_hub"`
	AllHubPossible  bool    `json:"all_hub_possible"`
	HubTripSaves    float64 `json:"hub_trip_saves"` // cost avoided by buying the hub lines there
	HubTripM3       float64 `json:"hub_trip_m3"`
	StockFetchM3    float64 `json:"stock_fetch_m3"`
	ProductM3       float64 `json:"product_m3"`

	BuildDays    float64 `json:"build_days"`
	SellDays     float64 `json:"sell_days"` // on-hand units of the product sell first
	OnHand       int64   `json:"on_hand"`
	ProfitPerDay float64 `json:"profit_per_day"` // over build and sell time together

	Materials []BuildSourcing `json:"materials"`
}

// SuggestBuilds ranks candidates by profit per day the ISK is tied up and
// hands out owned stock best first. At most one suggestion per product: two
// blueprints for the same item compete for the same buyers.
func SuggestBuilds(cands []BuildCandidate, stock map[int32]BuildStock, opts BuildSuggestOptions) []BuildSuggestion {
	minReturn := opts.MinReturnPct
	if minReturn <= 0 {
		minReturn = BuildSuggestMinReturnPct
	}
	remaining := make(map[int32]BuildStock, len(stock))
	for k, v := range stock {
		remaining[k] = v
	}

	type scored struct {
		c BuildCandidate
		s BuildSuggestion
	}
	order := make([]scored, 0, len(cands))
	for _, c := range cands {
		s, ok := sourceBuild(c, remaining, opts)
		if ok && s.Profit > 0 && s.ReturnPct >= minReturn {
			order = append(order, scored{c, s})
		}
	}
	sort.SliceStable(order, func(i, j int) bool {
		return order[i].s.ProfitPerDay > order[j].s.ProfitPerDay
	})

	out := []BuildSuggestion{}
	seen := map[int32]bool{}
	for _, o := range order {
		if opts.Limit > 0 && len(out) >= opts.Limit {
			break
		}
		if seen[o.c.ProductTypeID] {
			continue
		}
		// Stock may have gone to a better suggestion since the first pass.
		s, ok := sourceBuild(o.c, remaining, opts)
		if !ok || s.Profit <= 0 || s.ReturnPct < minReturn {
			continue
		}
		seen[o.c.ProductTypeID] = true
		for _, m := range s.Materials {
			left := remaining[m.TypeID]
			left.Far -= m.StockFar
			left.Near -= m.FromStock - m.StockFar
			remaining[m.TypeID] = left
		}
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ProfitPerDay > out[j].ProfitPerDay })
	return out
}

// sourceBuild works out where every material comes from and what that leaves.
// ok is false when some material can be had nowhere.
func sourceBuild(c BuildCandidate, stock map[int32]BuildStock, opts BuildSuggestOptions) (BuildSuggestion, bool) {
	s := BuildSuggestion{
		Key: c.Key, ProductTypeID: c.ProductTypeID, Runs: c.Runs, Units: c.Units,
		OtherCost: c.OtherCost, OnHand: c.OnHand, Materials: []BuildSourcing{},
		AllNearPossible: true, AllHubPossible: true,
	}
	if c.Units <= 0 || c.DailyVolume <= 0 {
		return s, false
	}
	haulPerM3 := opts.HaulISKPerM3Jump * float64(opts.HubJumps)
	quote := func(q BuildQuote, typeID int32, qty int64) (float64, bool) {
		if q == nil {
			return 0, false
		}
		cost, filled := q(typeID, qty)
		return cost, cost > 0 && filled >= qty
	}

	var bought, allNear, allHub, materialHaul, billValue float64
	used := map[int32]BuildStock{}
	for _, m := range c.Materials {
		if m.Qty <= 0 {
			continue
		}
		have := stock[m.TypeID]
		have.Near -= used[m.TypeID].Near
		have.Far -= used[m.TypeID].Far
		near := min(max(have.Near, 0), m.Qty)
		far := min(max(have.Far, 0), m.Qty-near)
		used[m.TypeID] = BuildStock{Near: used[m.TypeID].Near + near, Far: used[m.TypeID].Far + far}

		line := BuildSourcing{
			TypeID: m.TypeID, TypeName: m.TypeName, Qty: m.Qty,
			FromStock: near + far, StockFar: far, ToBuy: m.Qty - near - far,
			Source: BuildSourceStock,
		}
		line.StockValue = float64(line.FromStock) * m.UnitValue
		line.VolumeM3 = float64(line.ToBuy) * m.UnitVolume
		s.StockValue += line.StockValue
		s.StockFetchM3 += float64(far) * m.UnitVolume
		billValue += float64(m.Qty) * m.UnitValue

		if line.ToBuy > 0 {
			nearCost, nearOK := quote(opts.Near, m.TypeID, line.ToBuy)
			hubCost, hubOK := quote(opts.Hub, m.TypeID, line.ToBuy)
			haul := line.VolumeM3 * haulPerM3
			if hubOK {
				line.HubCost = hubCost + haul
				allHub += line.HubCost
			} else {
				s.AllHubPossible = false
			}
			if nearOK {
				line.NearCost = nearCost
				allNear += nearCost
			} else {
				s.AllNearPossible = false
			}
			switch {
			case nearOK && (!hubOK || nearCost <= line.HubCost):
				line.Source, line.BuyCost = BuildSourceNear, nearCost
				bought += nearCost
			case hubOK:
				line.Source, line.BuyCost = BuildSourceHub, hubCost
				bought += hubCost
				materialHaul += haul
				s.HubTripM3 += line.VolumeM3
				if nearOK {
					s.HubTripSaves += nearCost - line.HubCost
				}
			default:
				return s, false
			}
		}
		s.Materials = append(s.Materials, line)
	}

	s.ProductM3 = float64(c.Units) * c.ProductUnitVol
	productHaul := s.ProductM3 * haulPerM3
	s.HaulCost = materialHaul + productHaul
	s.Revenue = c.NetUnitRevenue * float64(c.Units)
	s.CashNeeded = bought + c.OtherCost + s.HaulCost
	s.TotalCost = s.CashNeeded + s.StockValue
	s.Profit = s.Revenue - s.TotalCost
	if s.TotalCost > 0 {
		s.ReturnPct = s.Profit / s.TotalCost * 100
	}
	fixed := c.OtherCost + s.StockValue + productHaul
	if s.AllNearPossible {
		s.ProfitAllNear = s.Revenue - fixed - allNear
	}
	if s.AllHubPossible {
		s.ProfitAllHub = s.Revenue - fixed - allHub
	}
	if billValue > 0 {
		s.OwnedPct = s.StockValue / billValue * 100
	}
	s.ReadyNow = true
	for _, m := range s.Materials {
		if m.ToBuy > 0 {
			s.ReadyNow = false
			break
		}
	}

	share := opts.MarketShare
	if share <= 0 {
		share = BuildSuggestMarketShare
	}
	s.BuildDays = c.JobSeconds / 86400
	s.SellDays = float64(c.Units+c.OnHand) / (c.DailyVolume * share)
	// A day is the floor: nobody restarts a batch more often than that, and
	// without it a five-minute ammo job outranks everything.
	s.ProfitPerDay = s.Profit / math.Max(s.BuildDays+s.SellDays, 1)

	sort.SliceStable(s.Materials, func(i, j int) bool {
		a, b := s.Materials[i], s.Materials[j]
		if (a.ToBuy > 0) != (b.ToBuy > 0) {
			return a.ToBuy > 0
		}
		return a.BuyCost+a.StockValue > b.BuyCost+b.StockValue
	})
	return s, true
}
