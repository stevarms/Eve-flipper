package engine

import (
	"math"
	"testing"
)

func derivedWith(current, p50 float64, pctile float64, vol float64, rev MeanReversionProfile) MarketDerived {
	return MarketDerived{
		Percentiles: PricePercentiles{
			Basis: PercentileBasisHistory, Current: current, P50: p50,
			CurrentPercentile: pctile, AvgDailyVolume: vol, Min: current * 0.8, Max: p50 * 1.5,
		},
		Reversion: rev,
	}
}

func reverting(days float64) MeanReversionProfile {
	return MeanReversionProfile{Basis: RecoveryBasisHistory, Episodes: recoveryMinEpisodes, MedianDays: days}
}

func holding(price float64, qty int64) CapitalHolding {
	value := price * float64(qty)
	return CapitalHolding{
		TypeID: 1, TypeName: "Thing", Qty: qty, TradeableQty: qty,
		CostBasis: value, DaysHeld: 10,
		MarketPrice: price, MarketValue: value, NetProceeds: value * 0.95,
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6*math.Max(1, math.Abs(b)) }

func TestCapitalReviewHurdleSelection(t *testing.T) {
	if r, b := CapitalHurdle(CapitalReviewInput{}); r != CapitalReviewDefaultHurdlePctDay || b != "default" {
		t.Fatalf("default: got %v %s", r, b)
	}
	if r, b := CapitalHurdle(CapitalReviewInput{MeasuredReturnPctDay: 0.8}); r != 0.8 || b != "measured" {
		t.Fatalf("measured: got %v %s", r, b)
	}
	if r, b := CapitalHurdle(CapitalReviewInput{MeasuredReturnPctDay: 0.8, HurdleOverridePctDay: 0.1}); r != 0.1 || b != "override" {
		t.Fatalf("override: got %v %s", r, b)
	}
}

func TestCapitalReviewDecliningIsSell(t *testing.T) {
	h := holding(200e6, 15)
	rev := reverting(20)
	rev.Declining = true
	rev.TrendPctDay = -0.3
	h.Derived = derivedWith(200e6, 260e6, 5, 40, rev)
	got := BuildCapitalReview(CapitalReviewInput{Holdings: []CapitalHolding{h}})
	row := got.Rows[0]
	if row.Verdict != CapitalVerdictDecline {
		t.Fatalf("verdict = %s, want decline (%s)", row.Verdict, row.Reason)
	}
	if !near(got.Summary.FreeableISK, row.ValueNowISK) {
		t.Fatalf("freeable %v != value %v", got.Summary.FreeableISK, row.ValueNowISK)
	}
}

func TestCapitalReviewDipWorthWaiting(t *testing.T) {
	// 30% below median, recovers in ~10 days: 30% upside dwarfs 10 days at 0.25%.
	h := holding(100, 1000)
	h.Derived = derivedWith(100, 130, 8, 5000, reverting(10))
	row := BuildCapitalReview(CapitalReviewInput{Holdings: []CapitalHolding{h}}).Rows[0]
	if row.Verdict != CapitalVerdictHold {
		t.Fatalf("verdict = %s, want hold (%s)", row.Verdict, row.Reason)
	}
	if !near(row.UpsideISK, row.ValueNowISK*0.3) {
		t.Fatalf("upside = %v, want %v", row.UpsideISK, row.ValueNowISK*0.3)
	}
	if row.ExpectedBasis != "median" || row.WaitDays != 10 {
		t.Fatalf("basis %s wait %v", row.ExpectedBasis, row.WaitDays)
	}
}

func TestCapitalReviewSlowSmallRecoveryIsSell(t *testing.T) {
	// 3% upside over 60 days at 0.25%/day = 15% carry: not worth it.
	h := holding(100, 1000)
	h.Derived = derivedWith(100, 103, 30, 5000, reverting(60))
	row := BuildCapitalReview(CapitalReviewInput{Holdings: []CapitalHolding{h}}).Rows[0]
	if row.Verdict != CapitalVerdictSell {
		t.Fatalf("verdict = %s, want sell (%s)", row.Verdict, row.Reason)
	}
	if row.HoldValueISK >= 0 {
		t.Fatalf("hold value should be negative, got %v", row.HoldValueISK)
	}
}

func TestCapitalReviewAboveMedianIsSell(t *testing.T) {
	h := holding(100, 10)
	h.Derived = derivedWith(100, 90, 80, 500, reverting(10))
	row := BuildCapitalReview(CapitalReviewInput{Holdings: []CapitalHolding{h}}).Rows[0]
	if row.Verdict != CapitalVerdictSell || row.ExpectedBasis != "none" {
		t.Fatalf("verdict = %s basis %s", row.Verdict, row.ExpectedBasis)
	}
}

func TestCapitalReviewTargetMet(t *testing.T) {
	h := holding(100, 10)
	h.TargetPrice = 95
	row := BuildCapitalReview(CapitalReviewInput{Holdings: []CapitalHolding{h}}).Rows[0]
	if row.Verdict != CapitalVerdictTargetMet {
		t.Fatalf("verdict = %s", row.Verdict)
	}
}

func TestCapitalReviewTargetWithoutHistoryAssumesNothing(t *testing.T) {
	h := holding(100, 10)
	h.TargetPrice = 200
	row := BuildCapitalReview(CapitalReviewInput{Holdings: []CapitalHolding{h}}).Rows[0]
	if row.Verdict != CapitalVerdictReview || row.WaitDays != 0 || row.ClimbBasis != RecoveryBasisNone {
		t.Fatalf("verdict %s wait %v basis %s", row.Verdict, row.WaitDays, row.ClimbBasis)
	}
	// 100% upside at 0.25%/day.
	if !near(row.BreakEvenDays, 400) {
		t.Fatalf("break-even %v, want 400", row.BreakEvenDays)
	}
}

func TestCapitalReviewNoHistoryIsReview(t *testing.T) {
	row := BuildCapitalReview(CapitalReviewInput{Holdings: []CapitalHolding{holding(100, 10)}}).Rows[0]
	if row.Verdict != CapitalVerdictReview {
		t.Fatalf("verdict = %s", row.Verdict)
	}
	if row.DaysToExit != -1 {
		t.Fatalf("days to exit should be unknown, got %v", row.DaysToExit)
	}
}

func TestCapitalReviewNoPrice(t *testing.T) {
	h := holding(0, 10)
	h.CostBasis = 1000
	row := BuildCapitalReview(CapitalReviewInput{Holdings: []CapitalHolding{h}}).Rows[0]
	if row.Verdict != CapitalVerdictNoPrice {
		t.Fatalf("verdict = %s", row.Verdict)
	}
}

func TestCapitalReviewIlliquidAndSorting(t *testing.T) {
	small := holding(10, 10)
	small.TypeID = 2
	small.Derived = derivedWith(10, 10, 50, 1000, reverting(5))
	big := holding(1e9, 20)
	big.TypeID = 3
	big.Derived = derivedWith(1e9, 1e9, 50, 2, reverting(5)) // 20 / (2*0.2) = 50 days
	got := BuildCapitalReview(CapitalReviewInput{
		Holdings:  []CapitalHolding{small, big},
		WalletISK: 1e9, BuyOrderISK: 5e8,
	})
	if got.Rows[0].TypeID != 3 {
		t.Fatalf("biggest carry should sort first, got %d", got.Rows[0].TypeID)
	}
	if !got.Rows[0].Illiquid || !near(got.Rows[0].DaysToExit, 50) {
		t.Fatalf("illiquid %v days %v", got.Rows[0].Illiquid, got.Rows[0].DaysToExit)
	}
	wantTotal := 1e9 + 5e8 + got.Summary.HoldingsISK
	if !near(got.Summary.TotalISK, wantTotal) {
		t.Fatalf("total %v want %v", got.Summary.TotalISK, wantTotal)
	}
	if !near(got.Summary.CarryISKPerDay, (got.Rows[0].ValueNowISK+got.Rows[1].ValueNowISK)*0.0025) {
		t.Fatalf("carry %v", got.Summary.CarryISKPerDay)
	}
}

func TestCapitalReviewPartialReserveValuesOnlyTradeable(t *testing.T) {
	h := holding(100, 5) // value after fees 475
	h.ReservedQty = 1
	h.Derived = derivedWith(100, 100, 50, 500, reverting(5))
	got := BuildCapitalReview(CapitalReviewInput{Holdings: []CapitalHolding{h}})
	row := got.Rows[0]
	if row.TradeableQty != 4 || row.KeptQty != 1 {
		t.Fatalf("tradeable %d kept %d", row.TradeableQty, row.KeptQty)
	}
	if !near(row.ValueNowISK, 380) || !near(row.KeptValueISK, 95) {
		t.Fatalf("value %v kept %v", row.ValueNowISK, row.KeptValueISK)
	}
	if !near(row.CarryISKPerDay, 380*0.0025) {
		t.Fatalf("carry %v should cover tradeable units only", row.CarryISKPerDay)
	}
	if !near(got.Summary.TotalISK, 475) || !near(got.Summary.KeptISK, 95) {
		t.Fatalf("total %v kept %v", got.Summary.TotalISK, got.Summary.KeptISK)
	}
}

func TestCapitalReviewFullyKeptIsNeverAdvised(t *testing.T) {
	kept := holding(300e6, 1)
	kept.TypeID = 9
	kept.ReservedQty = 1
	kept.RuleNote = "Moving to mission hub"
	rev := reverting(10)
	rev.Declining = true
	kept.Derived = derivedWith(300e6, 400e6, 5, 10, rev)
	other := holding(10, 10)
	other.TypeID = 2
	got := BuildCapitalReview(CapitalReviewInput{Holdings: []CapitalHolding{kept, other}})
	last := got.Rows[len(got.Rows)-1]
	if last.TypeID != 9 || last.Verdict != CapitalVerdictKept {
		t.Fatalf("kept row should sort last with verdict kept, got %d %s", last.TypeID, last.Verdict)
	}
	if last.CarryISKPerDay != 0 || got.Summary.FreeableISK != 0 {
		t.Fatalf("kept row must not carry or be freeable: carry %v freeable %v", last.CarryISKPerDay, got.Summary.FreeableISK)
	}
	if got.Summary.VerdictCounts[CapitalVerdictKept] != 1 {
		t.Fatalf("counts %v", got.Summary.VerdictCounts)
	}
}

func TestCapitalReviewShallowDeclineDoesNotDecide(t *testing.T) {
	// Significant but shallow: priced into the hold case, not a verdict.
	h := holding(100, 1000)
	rev := reverting(10)
	rev.Declining = true
	rev.TrendPctDay = -0.03
	h.Derived = derivedWith(100, 130, 8, 5000, rev)
	row := BuildCapitalReview(CapitalReviewInput{Holdings: []CapitalHolding{h}}).Rows[0]
	if row.Verdict != CapitalVerdictHold {
		t.Fatalf("verdict = %s, want hold (%s)", row.Verdict, row.Reason)
	}
	wantHold := row.UpsideISK - row.CarryISKPerDay*10 - row.ValueNowISK*0.0003*10
	if !near(row.HoldValueISK, wantHold) {
		t.Fatalf("hold value %v want %v (drift priced in)", row.HoldValueISK, wantHold)
	}
}

func TestCapitalReviewUntrackedUnitsHaveNoGain(t *testing.T) {
	h := holding(100, 20) // value 1900 after fees
	h.UntrackedQty = 15
	h.CostBasis = 5 * 80 // only the 5 tracked units, bought at 80
	row := BuildCapitalReview(CapitalReviewInput{Holdings: []CapitalHolding{h}}).Rows[0]
	if !near(row.ValueNowISK, 1900) {
		t.Fatalf("value %v: untracked units must still be valued", row.ValueNowISK)
	}
	if !near(row.UnrealizedISK, 5*95-400) {
		t.Fatalf("unrealized %v want %v", row.UnrealizedISK, 5*95.0-400)
	}
}

// Your own ships count toward what you are worth, apart from stock for sale:
// no carry, no verdict asking you to sell them, and not mixed into "kept".
func TestCapitalReviewCountsShipsInUseApartFromStock(t *testing.T) {
	in := CapitalReviewInput{
		WalletISK: 1e9,
		Holdings: []CapitalHolding{
			// One Golem, flown: all in use.
			{TypeID: 1, TypeName: "Golem", Qty: 1, InUseQty: 1, CostBasis: 2e9,
				MarketPrice: 2e9, MarketValue: 2e9, NetProceeds: 1.8e9},
			// Four launchers: one fitted, one kept by rule, two for sale.
			{TypeID: 2, TypeName: "Launcher", Qty: 4, InUseQty: 1, ReservedQty: 1, TradeableQty: 2,
				CostBasis: 400, MarketPrice: 100, MarketValue: 400, NetProceeds: 400},
		},
	}
	rev := BuildCapitalReview(in)
	s := rev.Summary

	if math.Abs(s.InUseISK-(1.8e9+100)) > 1e-6 {
		t.Errorf("in use = %v, want the Golem plus one launcher", s.InUseISK)
	}
	if math.Abs(s.KeptISK-100) > 1e-6 || math.Abs(s.HoldingsISK-200) > 1e-6 {
		t.Errorf("kept=%v holdings=%v, want 100 and 200", s.KeptISK, s.HoldingsISK)
	}
	if math.Abs(s.TotalISK-(1e9+1.8e9+400)) > 1e-6 {
		t.Errorf("total = %v, want wallet plus everything held", s.TotalISK)
	}
	for _, r := range rev.Rows {
		switch r.TypeName {
		case "Golem":
			if r.Verdict != CapitalVerdictKept || r.CarryISKPerDay != 0 || r.InUseQty != 1 || r.KeptQty != 0 {
				t.Errorf("golem row = %+v, want kept, no carry, 1 in use", r)
			}
		case "Launcher":
			if r.TradeableQty != 2 || r.KeptQty != 1 || r.InUseQty != 1 {
				t.Errorf("launcher tradeable=%d kept=%d in use=%d, want 2/1/1", r.TradeableQty, r.KeptQty, r.InUseQty)
			}
		}
	}
}
