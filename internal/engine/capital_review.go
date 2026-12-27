package engine

import (
	"fmt"
	"math"
	"sort"
)

// capital_review.go — "where is my ISK, and is it earning its keep?"
//
// Positions answers "is this in profit". This answers the question the
// Positions tab cannot: what is it costing me to keep holding it. A holding
// that is up 5% after four months is a loss next to what the same ISK would
// have made turning over every few days, and nothing on the existing tabs
// says so.
//
// The model, per holding, in ISK:
//
//	carry/day    = value now × hurdle rate
//	upside       = value now × (expected price / today's price − 1)
//	hold value   = upside − carry/day × days we expect to wait
//
// The hurdle rate is the user's own measured return on capital when there is
// one — the honest yardstick, because it is what the ISK actually does when
// it is not parked — and a stated default otherwise.
//
// How long we expect to wait, and how often waiting works at all, is read from
// the item's own history (price_climb.go): what happened after past days priced
// like today. With no such record the review says so; it never assumes a wait.
//
// The expected price is deliberately conservative: a target the user set, or
// the year's median when the history shows the item has a record of coming
// back from dips, and otherwise today's price. We never project a peak.

// CapitalReviewDefaultHurdlePctDay is used when the user has no measured
// return. 0.25%/day is roughly 7.8% a month — modest for station trading,
// generous for a long hold, which is the comparison this view exists to make.
const CapitalReviewDefaultHurdlePctDay = 0.25

// capitalReviewExitShare is the share of an item's daily regional volume one
// seller can expect to move without walking the price down. Deliberately low:
// the volume figure is both sides of the book across every station.
const capitalReviewExitShare = 0.2

// CapitalReviewLongHoldDays is the expected wait beyond which a hold is flagged
// as tying ISK up, even when the arithmetic favours it.
const CapitalReviewLongHoldDays = 30.0

// capitalReviewIlliquidDays is the days-to-exit beyond which a holding is
// flagged as hard to get out of, whatever its verdict.
const capitalReviewIlliquidDays = 14.0

// capitalReviewDeclineFloorPctDay is how steep a statistically significant
// downtrend must be before it alone decides the verdict. A year of daily
// prices makes even -0.03%/day "significant"; at that rate the drift is a
// rounding error next to the carry cost, so it is priced into the hold case
// instead of overriding it. -0.1%/day is about -30% a year.
const capitalReviewDeclineFloorPctDay = 0.1

// Verdicts. Ordered roughly from "act now" to "leave it".
const (
	CapitalVerdictTargetMet = "target_met" // your own target was reached: sell
	CapitalVerdictDecline   = "decline"    // price trend is falling: waiting loses more
	CapitalVerdictSell      = "sell"       // carry cost exceeds the realistic upside
	CapitalVerdictHold      = "hold"       // the expected recovery pays for the wait
	CapitalVerdictReview    = "review"     // not enough history to say
	CapitalVerdictNoPrice   = "no_price"   // nothing on the market to value it by
	CapitalVerdictKept      = "kept"       // every unit is reserved by the pilot
)

// CapitalLocation is where one pile of a holding physically sits.
type CapitalLocation struct {
	Qty           int64  `json:"qty"`
	LocationName  string `json:"location_name"`
	ContainerName string `json:"container_name,omitempty"`
	Flag          string `json:"flag,omitempty"`
	CharacterName string `json:"character_name,omitempty"`
}

// CapitalHolding is one held item, already priced by the positions view.
type CapitalHolding struct {
	TypeID       int32
	TypeName     string
	Qty          int64
	TradeableQty int64
	CostBasis    float64
	DaysHeld     int
	// MarketPrice is the hub's best sell; MarketValue and NetProceeds are
	// over the whole Qty, NetProceeds after sales tax and broker fee.
	MarketPrice float64
	MarketValue float64
	NetProceeds float64
	ListedQty   int64
	// TargetPrice is the user's holding rule, zero for none.
	TargetPrice float64
	// ReservedQty is units the pilot keeps back (ships they fly, stock on
	// its way to a hub). They are never valued as idle capital or advised
	// for sale. RuleNote is the pilot's reason, if they gave one.
	ReservedQty int64
	RuleNote    string
	// InUseQty is units (inside Qty) that are assembled ships or aboard one.
	// Like reserved units they are valued in the total and never advised for
	// sale, but they are reported apart: nobody chose to keep them, they are
	// being flown.
	InUseQty int64
	// UntrackedQty is units held (in hangars or on sell orders) that the
	// trade history has no purchase for, so no cost basis. They are valued
	// and judged like the rest; CostBasis covers only Qty - UntrackedQty.
	UntrackedQty int64
	// Locations is where the stack sits, biggest pile first. Empty means
	// asset coverage was unavailable, not that the hangar is empty.
	Locations []CapitalLocation
	// Derived is the item's price history reduced to percentiles and a
	// recovery fit. A zero value (Basis "") means it was not looked up.
	Derived MarketDerived
}

// CapitalReviewInput is everything the review reads. No api types, so it is
// testable from plain structs.
type CapitalReviewInput struct {
	Holdings     []CapitalHolding
	WalletISK    float64
	BuyOrderISK  float64 // escrow on open buy orders
	SellOrderISK float64 // value of open sell orders (already inside holdings)
	// MeasuredReturnPctDay is the user's realized return on capital, 0 when
	// there is no journal history to measure it from.
	MeasuredReturnPctDay float64
	// HurdleOverridePctDay, when > 0, wins over both measured and default.
	HurdleOverridePctDay float64
}

// CapitalReviewRow is one holding with its verdict and the working behind it.
type CapitalReviewRow struct {
	TypeID       int32  `json:"type_id"`
	TypeName     string `json:"type_name"`
	Qty          int64  `json:"qty"`
	TradeableQty int64  `json:"tradeable_qty"`
	ListedQty    int64  `json:"listed_qty"`
	KeptQty      int64  `json:"kept_qty"`
	UntrackedQty int64  `json:"untracked_qty,omitempty"`
	KeptNote     string `json:"kept_note,omitempty"`
	// KeptValueISK is what the kept units are worth after fees: counted in
	// the total, never in carry or freeable. CostBasis, ValueNowISK and all
	// that derives from them cover the tradeable units only.
	KeptValueISK float64 `json:"kept_value_isk"`
	// InUseQty and InUseValueISK are the units that are your own ships or
	// fitted to them: in the total, apart from kept, never for sale.
	InUseQty      int64   `json:"in_use_qty,omitempty"`
	InUseValueISK float64 `json:"in_use_value_isk,omitempty"`
	CostBasis     float64 `json:"cost_basis"`
	DaysHeld      int     `json:"days_held"`
	MarketPrice   float64 `json:"market_price"`
	ValueNowISK   float64 `json:"value_now_isk"` // net of fees
	UnrealizedISK float64 `json:"unrealized_isk"`

	// What holding costs.
	CarryISKPerDay float64 `json:"carry_isk_per_day"`
	// CarrySoFarISK is what the cost basis would have earned at the hurdle
	// rate over the days already held — the part of the decision that is
	// already spent, shown because it is what people underestimate.
	CarrySoFarISK float64 `json:"carry_so_far_isk"`

	// How fast it could be turned back into ISK.
	AvgDailyVolume float64 `json:"avg_daily_volume"`
	DaysToExit     float64 `json:"days_to_exit"` // -1 = unknown
	Illiquid       bool    `json:"illiquid"`

	// What the history says.
	HistoryBasis      string  `json:"history_basis"`    // history | none
	PricePercentile   float64 `json:"price_percentile"` // 0 = cheapest all year
	YearMedianPrice   float64 `json:"year_median_price"`
	YearLowPrice      float64 `json:"year_low_price"`
	YearHighPrice     float64 `json:"year_high_price"`
	TrendPctDay       float64 `json:"trend_pct_day"`
	Declining         bool    `json:"declining"`
	Reverts           bool    `json:"reverts"`
	RecoveryEpisodes  int     `json:"recovery_episodes"`
	RecoveryMedianDay float64 `json:"recovery_median_days"`

	// The hold case.
	ExpectedPrice float64 `json:"expected_price"`
	ExpectedBasis string  `json:"expected_basis"` // target | median | none
	WaitDays      float64 `json:"wait_days"`
	// ClimbBasis is "history" when the chance and the wait below come from the
	// item's own record, "none" when there is none and WaitDays is not known.
	ClimbBasis      string  `json:"climb_basis"`
	ClimbChancePct  float64 `json:"climb_chance_pct"`
	ClimbMedianDays float64 `json:"climb_median_days"`
	// BreakEvenDays is how long the wait may take before carry eats the whole
	// upside. Needs no history, so it is there even when the rest is not.
	BreakEvenDays float64 `json:"break_even_days"`
	// LongHold marks a hold expected to tie the ISK up past
	// CapitalReviewLongHoldDays.
	LongHold     bool    `json:"long_hold"`
	UpsideISK    float64 `json:"upside_isk"`
	HoldValueISK float64 `json:"hold_value_isk"`
	TargetPrice  float64 `json:"target_price,omitempty"`

	Locations []CapitalLocation `json:"locations,omitempty"`

	Verdict string `json:"verdict"`
	Reason  string `json:"reason"`
}

// CapitalReviewSummary is the header: where the ISK is, and what it costs.
type CapitalReviewSummary struct {
	WalletISK      float64 `json:"wallet_isk"`
	BuyOrderISK    float64 `json:"buy_order_isk"`
	HoldingsISK    float64 `json:"holdings_isk"`
	KeptISK        float64 `json:"kept_isk"`
	InUseISK       float64 `json:"in_use_isk"`
	SellOrderISK   float64 `json:"sell_order_isk"`
	TotalISK       float64 `json:"total_isk"`
	HurdlePctDay   float64 `json:"hurdle_pct_day"`
	HurdleBasis    string  `json:"hurdle_basis"` // measured | default | override
	CarryISKPerDay float64 `json:"carry_isk_per_day"`
	// FreeableISK is what the sell-side verdicts would return to the wallet,
	// and FreeableCarryISKPerDay what that stops costing.
	FreeableISK            float64 `json:"freeable_isk"`
	FreeableCarryISKPerDay float64 `json:"freeable_carry_isk_per_day"`
	IlliquidISK            float64 `json:"illiquid_isk"`
	// LongHoldISK is the value of holds flagged LongHold.
	LongHoldISK   float64        `json:"long_hold_isk"`
	VerdictCounts map[string]int `json:"verdict_counts"`
}

// CapitalReview is the whole answer.
type CapitalReview struct {
	Summary CapitalReviewSummary `json:"summary"`
	Rows    []CapitalReviewRow   `json:"rows"`
}

// CapitalHurdle resolves the rate holdings are measured against.
func CapitalHurdle(in CapitalReviewInput) (float64, string) {
	switch {
	case in.HurdleOverridePctDay > 0:
		return in.HurdleOverridePctDay, "override"
	case in.MeasuredReturnPctDay > 0:
		return in.MeasuredReturnPctDay, "measured"
	default:
		return CapitalReviewDefaultHurdlePctDay, "default"
	}
}

// BuildCapitalReview prices the cost of every holding and sorts the biggest
// drains first.
func BuildCapitalReview(in CapitalReviewInput) CapitalReview {
	hurdle, basis := CapitalHurdle(in)
	rate := hurdle / 100

	out := CapitalReview{
		Summary: CapitalReviewSummary{
			WalletISK:     math.Max(0, in.WalletISK),
			BuyOrderISK:   math.Max(0, in.BuyOrderISK),
			SellOrderISK:  math.Max(0, in.SellOrderISK),
			HurdlePctDay:  hurdle,
			HurdleBasis:   basis,
			VerdictCounts: map[string]int{},
		},
		Rows: make([]CapitalReviewRow, 0, len(in.Holdings)),
	}

	for _, h := range in.Holdings {
		if h.Qty <= 0 {
			continue
		}
		row := reviewHolding(h, rate)
		out.Rows = append(out.Rows, row)

		s := &out.Summary
		s.HoldingsISK += row.ValueNowISK
		s.KeptISK += row.KeptValueISK
		s.InUseISK += row.InUseValueISK
		s.CarryISKPerDay += row.CarryISKPerDay
		s.VerdictCounts[row.Verdict]++
		if row.Illiquid {
			s.IlliquidISK += row.ValueNowISK
		}
		if row.LongHold {
			s.LongHoldISK += row.ValueNowISK
		}
		switch row.Verdict {
		case CapitalVerdictTargetMet, CapitalVerdictDecline, CapitalVerdictSell:
			s.FreeableISK += row.ValueNowISK
			s.FreeableCarryISKPerDay += row.CarryISKPerDay
		}
	}

	s := &out.Summary
	s.TotalISK = s.WalletISK + s.BuyOrderISK + s.HoldingsISK + s.KeptISK + s.InUseISK

	// Fully kept rows go last: they are there for the record, not for action.
	sort.SliceStable(out.Rows, func(i, j int) bool {
		ki, kj := out.Rows[i].Verdict == CapitalVerdictKept, out.Rows[j].Verdict == CapitalVerdictKept
		if ki != kj {
			return kj
		}
		return out.Rows[i].CarryISKPerDay > out.Rows[j].CarryISKPerDay
	})
	return out
}

func reviewHolding(h CapitalHolding, rate float64) CapitalReviewRow {
	inUse := min(max(h.InUseQty, 0), h.Qty)
	reserved := min(max(h.ReservedQty, 0), h.Qty-inUse)
	tradeable := h.TradeableQty
	switch {
	case reserved > 0 || inUse > 0:
		tradeable = h.Qty - reserved - inUse
	case tradeable <= 0 || tradeable > h.Qty:
		// Rows from before reserves existed carry tradeable 0 with no reserve.
		tradeable = h.Qty
	}
	share := float64(tradeable) / float64(h.Qty)
	fullValue := math.Max(0, h.NetProceeds)

	row := CapitalReviewRow{
		TypeID:        h.TypeID,
		TypeName:      h.TypeName,
		Qty:           h.Qty,
		TradeableQty:  tradeable,
		ListedQty:     h.ListedQty,
		KeptQty:       h.Qty - tradeable - inUse,
		KeptNote:      h.RuleNote,
		KeptValueISK:  fullValue * float64(h.Qty-tradeable-inUse) / float64(h.Qty),
		InUseQty:      inUse,
		InUseValueISK: fullValue * float64(inUse) / float64(h.Qty),
		CostBasis:     h.CostBasis * share,
		DaysHeld:      h.DaysHeld,
		MarketPrice:   h.MarketPrice,
		ValueNowISK:   fullValue * share,
		TargetPrice:   h.TargetPrice,
		DaysToExit:    -1,
		HistoryBasis:  RecoveryBasisNone,
		ExpectedBasis: "none",
		ClimbBasis:    RecoveryBasisNone,
		Locations:     h.Locations,
		UntrackedQty:  h.UntrackedQty,
	}
	if tradeable == 0 {
		row.Verdict = CapitalVerdictKept
		switch {
		case inUse == h.Qty:
			row.Reason = fmt.Sprintf("All %d in use: assembled ships, or fitted to or carried in one. Counted in your total, not for sale.", h.Qty)
		case inUse > 0:
			row.Reason = fmt.Sprintf("%d in use (assembled or fitted) and %d kept by you. Counted in your total, not for sale.", inUse, row.KeptQty)
		default:
			row.Reason = fmt.Sprintf("You are keeping all %d.", h.Qty)
		}
		if h.RuleNote != "" && row.KeptQty > 0 {
			row.Reason += " " + h.RuleNote
		}
		return row
	}
	// Unrealized only over units with a known cost: untracked stock has no
	// basis, and counting its full value as gain would invent profit.
	tracked := h.Qty - h.UntrackedQty
	if tracked > 0 && row.ValueNowISK > 0 {
		perUnit := fullValue / float64(h.Qty)
		row.UnrealizedISK = (perUnit*float64(tracked) - h.CostBasis) * share
	}
	row.CarryISKPerDay = row.ValueNowISK * rate
	row.CarrySoFarISK = row.CostBasis * rate * float64(maxInt(h.DaysHeld, 0))

	pct := h.Derived.Percentiles
	rev := h.Derived.Reversion
	if pct.Basis == PercentileBasisHistory {
		row.HistoryBasis = PercentileBasisHistory
		row.PricePercentile = pct.CurrentPercentile
		row.YearMedianPrice = pct.P50
		row.YearLowPrice = pct.Min
		row.YearHighPrice = pct.Max
		row.AvgDailyVolume = pct.AvgDailyVolume
		if pct.AvgDailyVolume > 0 {
			row.DaysToExit = float64(tradeable) / (pct.AvgDailyVolume * capitalReviewExitShare)
			row.Illiquid = row.DaysToExit > capitalReviewIlliquidDays
		}
	}
	if rev.Basis == RecoveryBasisHistory {
		row.TrendPctDay = rev.TrendPctDay
		row.Declining = rev.Declining
		// rev.Reverts() refuses any significant decline; the floor applies
		// here for the same reason it does to the verdict.
		row.Reverts = rev.Episodes >= recoveryMinEpisodes &&
			!(rev.Declining && rev.TrendPctDay <= -capitalReviewDeclineFloorPctDay)
		row.RecoveryEpisodes = rev.Episodes
		row.RecoveryMedianDay = rev.MedianDays
	}

	if h.MarketPrice <= 0 || row.ValueNowISK <= 0 {
		row.Verdict = CapitalVerdictNoPrice
		row.Reason = "No sell orders at the hub to value it by."
		return row
	}

	// Target reached: the user already decided this is the price.
	if h.TargetPrice > 0 && h.MarketPrice >= h.TargetPrice {
		row.ExpectedPrice = h.MarketPrice
		row.ExpectedBasis = "target"
		row.Verdict = CapitalVerdictTargetMet
		row.Reason = fmt.Sprintf("Your target of %s is met (hub is %s). Selling frees %s.",
			todayISK(h.TargetPrice), todayISK(h.MarketPrice), todayISK(row.ValueNowISK))
		return row
	}

	// What we expect to get by waiting, as a ratio to today's price so the
	// hub's best sell and the history's daily average are never mixed.
	ratio := 1.0
	switch {
	case h.TargetPrice > 0:
		row.ExpectedBasis = "target"
		row.ExpectedPrice = h.TargetPrice
		ratio = h.TargetPrice / h.MarketPrice
	case row.Reverts && pct.Current > 0 && pct.P50 > pct.Current:
		row.ExpectedBasis = "median"
		ratio = pct.P50 / pct.Current
		row.ExpectedPrice = h.MarketPrice * ratio
	default:
		row.ExpectedPrice = h.MarketPrice
	}
	row.UpsideISK = row.ValueNowISK * (ratio - 1)

	if row.CarryISKPerDay > 0 && row.UpsideISK > 0 {
		row.BreakEvenDays = row.UpsideISK / row.CarryISKPerDay
	}

	climb, hasClimb := h.Derived.Climb.For((ratio - 1) * 100)
	horizon := h.Derived.Climb.HorizonDays
	switch {
	case hasClimb:
		row.ClimbBasis = RecoveryBasisHistory
		row.ClimbChancePct = climb.HitRate * 100
		row.ClimbMedianDays = climb.MedianDays
		row.WaitDays = climb.ExpectedWaitDays(horizon)
		// Misses are priced where they actually ended up, so a downtrend is
		// already in here and must not be charged a second time.
		row.HoldValueISK = row.ValueNowISK*climb.ExpectedReturnPct((ratio-1)*100)/100 -
			row.CarryISKPerDay*row.WaitDays
	case row.ExpectedBasis == "median":
		row.WaitDays = row.RecoveryMedianDay
		// A shallow downtrend is not a verdict on its own (see the floor
		// above), but it is a cost of waiting all the same.
		drift := 0.0
		if row.TrendPctDay < 0 {
			drift = row.ValueNowISK * (-row.TrendPctDay / 100) * row.WaitDays
		}
		row.HoldValueISK = row.UpsideISK - row.CarryISKPerDay*row.WaitDays - drift
	}
	steepDecline := row.Declining && row.TrendPctDay <= -capitalReviewDeclineFloorPctDay

	switch {
	case steepDecline:
		row.Verdict = CapitalVerdictDecline
		row.Reason = fmt.Sprintf("Price is trending down %.2f%%/day over the year — waiting has been losing, not recovering. Holding costs about %s/day against your return rate.",
			-row.TrendPctDay, todayISK(row.CarryISKPerDay))
	case row.ExpectedBasis == "none" && row.HistoryBasis != PercentileBasisHistory:
		row.Verdict = CapitalVerdictReview
		row.Reason = fmt.Sprintf("Not enough price history to judge a recovery. Holding costs about %s/day.",
			todayISK(row.CarryISKPerDay))
	case row.ExpectedBasis == "none" && row.PricePercentile >= 50:
		row.Verdict = CapitalVerdictSell
		row.Reason = fmt.Sprintf("Already at or above its usual price (%.0fth percentile of the year), so there is no recovery to wait for. Holding costs about %s/day.",
			row.PricePercentile, todayISK(row.CarryISKPerDay))
	case row.ExpectedBasis == "none":
		row.Verdict = CapitalVerdictSell
		row.Reason = fmt.Sprintf("Below its usual price (%.0fth percentile of the year), but it has no record of recovering from dips, so waiting is a bet rather than a plan. Holding costs about %s/day.",
			row.PricePercentile, todayISK(row.CarryISKPerDay))
	case hasClimb && row.HoldValueISK > 0:
		row.Verdict = CapitalVerdictHold
		row.Reason = fmt.Sprintf("Waiting for %s (%s) has paid off: %s. After the misses and %s/day of carry, holding is worth about %s more than selling now.",
			todayISK(row.ExpectedPrice), basisLabel(row.ExpectedBasis), climb.Record(horizon),
			todayISK(row.CarryISKPerDay), todayISK(row.HoldValueISK))
	case hasClimb:
		row.Verdict = CapitalVerdictSell
		row.Reason = fmt.Sprintf("Waiting for %s (%s) is not worth it: %s. Carry of %s/day uses up the whole gain after about %.0f days.",
			todayISK(row.ExpectedPrice), basisLabel(row.ExpectedBasis), climb.Record(horizon),
			todayISK(row.CarryISKPerDay), row.BreakEvenDays)
	case row.ExpectedBasis == "target":
		// Nothing to say how likely or how soon. The old answer was to assume
		// 30 days and call it a hold.
		row.Verdict = CapitalVerdictReview
		row.Reason = fmt.Sprintf("Your target of %s is %.0f%% above today's price, and there is not enough history to say whether or when it gets there. Waiting only pays if it happens within about %.0f days.",
			todayISK(h.TargetPrice), (ratio-1)*100, row.BreakEvenDays)
	case row.HoldValueISK > 0:
		row.Verdict = CapitalVerdictHold
		row.Reason = fmt.Sprintf("Expected %s upside to %s outweighs %s of carry. Its past dips took a median %.0f days to recover.",
			todayISK(row.UpsideISK), basisLabel(row.ExpectedBasis),
			todayISK(row.CarryISKPerDay*row.WaitDays), row.WaitDays)
	default:
		row.Verdict = CapitalVerdictSell
		row.Reason = fmt.Sprintf("The %s upside to %s does not cover ~%.0f days of carry (%s). The ISK earns more working.",
			todayISK(row.UpsideISK), basisLabel(row.ExpectedBasis), row.WaitDays,
			todayISK(row.CarryISKPerDay*row.WaitDays))
	}
	if row.Verdict == CapitalVerdictHold && row.WaitDays > CapitalReviewLongHoldDays {
		row.LongHold = true
		row.Reason += fmt.Sprintf(" Expect %s to be tied up for about %.0f days.", todayISK(row.ValueNowISK), row.WaitDays)
	}
	return row
}

func basisLabel(b string) string {
	if b == "target" {
		return "your target"
	}
	return "the year's median"
}
