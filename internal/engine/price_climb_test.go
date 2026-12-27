package engine

import (
	"math"
	"testing"
	"time"

	"eve-flipper/internal/esi"
)

func climbSeries(n int, price func(day int) float64) []esi.HistoryEntry {
	start := time.Date(2025, 11, 1, 0, 0, 0, 0, time.UTC)
	out := make([]esi.HistoryEntry, n)
	for i := range out {
		p := price(i)
		out[i] = esi.HistoryEntry{
			Date: start.AddDate(0, 0, i).Format("2006-01-02"), Average: p, Highest: p, Lowest: p, Volume: 100, OrderCount: 10,
		}
	}
	return out
}

func TestClimbProfileFlatPriceNeverClimbs(t *testing.T) {
	p := CalcClimbProfile(climbSeries(390, func(d int) float64 { return 100 + float64(d%2)*0.2 }))
	r, ok := p.For(12)
	if !ok || r.HitRate != 0 {
		t.Fatalf("flat price: ok=%v rung=%+v (%s)", ok, r, p.Reason)
	}
	if got := r.ExpectedWaitDays(p.HorizonDays); got != climbHorizonDays {
		t.Fatalf("a target never reached commits the whole horizon, got %v", got)
	}
}

func TestClimbProfileRegularCycle(t *testing.T) {
	// 60-day sine between 90 and 110, ending at a trough: +20% every time,
	// about half a cycle later.
	p := CalcClimbProfile(climbSeries(391, func(d int) float64 {
		return 100 - 10*math.Cos(2*math.Pi*float64(d-390)/60)
	}))
	r, ok := p.For(14)
	if !ok || r.RisePct != 15 {
		t.Fatalf("14%% should use the 15%% rung, got %+v ok=%v", r, ok)
	}
	if r.HitRate < 0.95 || r.MedianDays < 10 || r.MedianDays > 35 {
		t.Fatalf("cycle not recognised: %+v", r)
	}
	if top, _ := p.For(60); top.HitRate != 0 {
		t.Fatalf("+60%% never happened: %+v", top)
	}
}

func TestClimbProfileLeavesOutStartsWithoutFullFollowUp(t *testing.T) {
	// Flat for a year, then a jump in the last month. No start with a full
	// horizon behind it is near today's price or saw the jump early, and the
	// recent days that did must not count.
	p := CalcClimbProfile(climbSeries(390, func(d int) float64 {
		if d > 380 {
			return 130
		}
		return 100 + float64(d%2)*0.2
	}))
	r, ok := p.For(20)
	if !ok || r.HitRate > 0.2 {
		t.Fatalf("a single late jump should not look routine: %+v", r)
	}
}

func TestClimbProfileRefusesThinHistory(t *testing.T) {
	p := CalcClimbProfile(climbSeries(100, func(int) float64 { return 100 }))
	if _, ok := p.For(10); ok || p.Basis != RecoveryBasisNone || p.Reason == "" {
		t.Fatalf("100 days cannot support a 90-day replay: %+v", p)
	}
}

func climbOf(rise, rate, days, miss float64) ClimbProfile {
	return ClimbProfile{Basis: RecoveryBasisHistory, HorizonDays: climbHorizonDays, Starts: 60, Stretches: 3,
		Rungs: []ClimbRung{{RisePct: rise, HitRate: rate, MedianDays: days, MeanDays: days, MissReturnPct: miss}}}
}

// The case this file exists for: 15 Praxis near 242M with a 270.8M target, a
// flat-to-falling year and no recovery record. It used to say "hold".
func TestCapitalReviewPraxisTargetWithoutRecordIsNotHold(t *testing.T) {
	h := holding(242e6, 15)
	h.TargetPrice = 270.8e6
	rev := reverting(114)
	rev.Episodes, rev.TrendPctDay = 1, -0.03
	h.Derived = derivedWith(241e6, 230e6, 69, 117, rev)
	h.Derived.Climb = climbOf(12, 0.1, 60, -4)
	row := BuildCapitalReview(CapitalReviewInput{Holdings: []CapitalHolding{h}}).Rows[0]
	if row.Verdict != CapitalVerdictSell || row.HoldValueISK >= 0 {
		t.Fatalf("verdict %s hold value %v: %s", row.Verdict, row.HoldValueISK, row.Reason)
	}
	if !near(row.ClimbChancePct, 10) || !near(row.WaitDays, 0.1*60+0.9*90) {
		t.Fatalf("chance %v wait %v", row.ClimbChancePct, row.WaitDays)
	}
}

func TestCapitalReviewLongHoldIsFlagged(t *testing.T) {
	h := holding(100, 1000)
	h.TargetPrice = 150
	h.Derived = derivedWith(100, 100, 50, 5000, MeanReversionProfile{Basis: RecoveryBasisHistory})
	h.Derived.Climb = climbOf(50, 0.9, 50, 0)
	got := BuildCapitalReview(CapitalReviewInput{Holdings: []CapitalHolding{h}})
	row := got.Rows[0]
	if row.Verdict != CapitalVerdictHold || !row.LongHold {
		t.Fatalf("verdict %s long %v: %s", row.Verdict, row.LongHold, row.Reason)
	}
	if !near(got.Summary.LongHoldISK, row.ValueNowISK) {
		t.Fatalf("summary long hold %v", got.Summary.LongHoldISK)
	}
}
