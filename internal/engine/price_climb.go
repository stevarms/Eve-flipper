package engine

import (
	"fmt"
	"math"
	"sort"

	"eve-flipper/internal/esi"
)

// price_climb.go — "from a price like today's, how often did it climb X%, and
// how long did that take?"
//
// MeanReversionProfile answers whether dips return to trend. That says nothing
// about a target the pilot typed: a price can revert to trend every fortnight
// and still never see a level 12% above it. The capital review used to fill
// that gap with an assumed 30 days, which turned an unsupported target into
// "hold" and tied up ISK for months.
//
// So this replays the item's own history. Take the days whose price was closest
// to today's, look climbHorizonDays forward from each, and count how many saw
// the daily average rise by at least X%. Misses count as much as hits: they
// waited the whole horizon and ended wherever the price ended.
//
// Starts too recent to have a full horizon after them are left out whether or
// not they already hit. Keeping only the early hits would flatter every rate.

const (
	// climbHorizonDays is how long a hold is given before it counts as failed.
	// A quarter: past that the ISK has been "tied up for months".
	climbHorizonDays = 90

	// climbHistoryDays is how much history to replay. ESI serves about 390 to
	// 500 days; everything it has is wanted, since the last horizon's worth
	// only serves as outcomes.
	climbHistoryDays = 500

	// climbSimilarStarts is how many of the days closest to today's price are
	// used. Nearest rather than "within 5%" so a price at a yearly extreme
	// still has something to compare with.
	climbSimilarStarts = 60

	// Evidence gate: fewer usable starts, or all of them in one stretch, is
	// one anecdote counted many times.
	climbMinStarts    = 30
	climbMinStretches = 2

	// climbStretchGapDays separates two stretches of similar days.
	climbStretchGapDays = 14
)

// climbRungs are the rises measured, in percent. A target between two rungs is
// judged by the higher one, so rounding never makes a target look easier.
//
// Few of them, and rounded below, because this rides in the derived cache,
// which holds a summary per item for thousands of items.
var climbRungs = []float64{2, 5, 8, 12, 15, 20, 30, 50, 100}

// ClimbRung is the record for one size of rise.
type ClimbRung struct {
	RisePct float64 `json:"rise_pct"`
	// HitRate is the share of similar days (0-1) followed by the rise inside
	// the horizon.
	HitRate float64 `json:"hit_rate"`
	// MedianDays and MeanDays are how long the hits took. Zero with no hits.
	MedianDays float64 `json:"median_days"`
	MeanDays   float64 `json:"mean_days"`
	// MissReturnPct is where the price stood at the end of the horizon,
	// against the start, averaged over the misses. Usually negative.
	MissReturnPct float64 `json:"miss_return_pct"`
}

// ClimbProfile is the whole ladder, small enough to live in the derived cache.
type ClimbProfile struct {
	Basis       string      `json:"basis"` // history | none
	Reason      string      `json:"reason,omitempty"`
	HorizonDays int         `json:"horizon_days"`
	Starts      int         `json:"starts"`
	Stretches   int         `json:"stretches"`
	Rungs       []ClimbRung `json:"rungs,omitempty"`
}

// CalcClimbProfile replays the history. The series is regional daily averages,
// so a "hit" is a day the item traded at that level on average, not one lucky
// fill.
func CalcClimbProfile(history []esi.HistoryEntry) ClimbProfile {
	out := ClimbProfile{Basis: RecoveryBasisNone, HorizonDays: climbHorizonDays}
	points := recoveryPointsInWindow(history, climbHistoryDays)
	if len(points) == 0 {
		out.Reason = "not enough traded history"
		return out
	}
	now := points[len(points)-1]

	var starts []int
	for i, p := range points {
		if p.traded && now.day-p.day >= climbHorizonDays {
			starts = append(starts, i)
		}
	}
	sort.SliceStable(starts, func(a, b int) bool {
		return math.Abs(points[starts[a]].logAvg-now.logAvg) < math.Abs(points[starts[b]].logAvg-now.logAvg)
	})
	if len(starts) > climbSimilarStarts {
		starts = starts[:climbSimilarStarts]
	}
	sort.Ints(starts)
	out.Starts = len(starts)
	for i, idx := range starts {
		if i == 0 || points[idx].day-points[starts[i-1]].day > climbStretchGapDays {
			out.Stretches++
		}
	}
	// One unbroken stretch is still fine when it is the whole sample of a
	// steady item; what is refused is a short burst standing in for a year.
	span := 0.0
	if len(starts) > 0 {
		span = points[starts[len(starts)-1]].day - points[starts[0]].day
	}
	if len(starts) < climbMinStarts || (out.Stretches < climbMinStretches && span < climbHorizonDays) {
		out.Reason = "too few past days at a price like today's"
		return out
	}

	for _, rise := range climbRungs {
		need := math.Log(1 + rise/100)
		var days []float64
		var missSum float64
		misses := 0
		for _, i := range starts {
			hit := false
			end := points[i]
			for j := i + 1; j < len(points) && points[j].day-points[i].day <= climbHorizonDays; j++ {
				end = points[j]
				if points[j].traded && points[j].logAvg-points[i].logAvg >= need {
					days = append(days, points[j].day-points[i].day)
					hit = true
					break
				}
			}
			if !hit {
				misses++
				missSum += math.Exp(end.logAvg-points[i].logAvg) - 1
			}
		}
		rung := ClimbRung{RisePct: rise, HitRate: float64(len(days)) / float64(len(starts))}
		if len(days) > 0 {
			sum := 0.0
			for _, d := range days {
				sum += d
			}
			rung.MeanDays = sum / float64(len(days))
			sort.Float64s(days)
			rung.MedianDays = percentile(days, 50)
		}
		if misses > 0 {
			rung.MissReturnPct = missSum / float64(misses) * 100
		}
		rung.HitRate = climbRound(rung.HitRate, 1000)
		rung.MedianDays = climbRound(rung.MedianDays, 10)
		rung.MeanDays = climbRound(rung.MeanDays, 10)
		rung.MissReturnPct = climbRound(rung.MissReturnPct, 100)
		out.Rungs = append(out.Rungs, rung)
	}
	out.Basis = RecoveryBasisHistory
	return out
}

func climbRound(v, scale float64) float64 { return math.Round(v*scale) / scale }

// For returns the record for a rise of at least risePct. ok is false when there
// is no evidence. A rise beyond the ladder reports the top rung.
func (p ClimbProfile) For(risePct float64) (ClimbRung, bool) {
	if p.Basis != RecoveryBasisHistory || len(p.Rungs) == 0 || risePct <= 0 {
		return ClimbRung{}, false
	}
	for _, r := range p.Rungs {
		// Tolerance so a target of exactly +10% reads the 10% rung.
		if r.RisePct >= risePct-1e-9 {
			return r, true
		}
	}
	return p.Rungs[len(p.Rungs)-1], true
}

// ExpectedWaitDays is how long the ISK is really committed: hits leave when
// they hit, misses sit out the horizon.
func (r ClimbRung) ExpectedWaitDays(horizon int) float64 {
	return r.HitRate*r.MeanDays + (1-r.HitRate)*float64(horizon)
}

// ExpectedReturnPct is the average outcome of waiting for gainPct and giving up
// at the horizon, before what the ISK could have earned elsewhere.
func (r ClimbRung) ExpectedReturnPct(gainPct float64) float64 {
	return r.HitRate*gainPct + (1-r.HitRate)*r.MissReturnPct
}

// Record is the evidence as a sentence fragment.
func (r ClimbRung) Record(horizon int) string {
	if r.HitRate <= 0 {
		return fmt.Sprintf("from prices like today's it never rose %.0f%% within %d days", r.RisePct, horizon)
	}
	return fmt.Sprintf("from prices like today's it rose %.0f%% within %d days %.0f%% of the time, typically in %.0f days",
		r.RisePct, horizon, r.HitRate*100, r.MedianDays)
}
