package engine

import "math"

// floatToInt32 converts a non-negative float count to int32, saturating at
// math.MaxInt32. A plain int32(f) of a value past the range is not clamped
// by Go: on amd64 it comes out as math.MinInt32, so a 10B ISK budget on a
// 1 ISK item became a negative "units you can afford" and the item vanished.
func floatToInt32(f float64) int32 {
	switch {
	case math.IsNaN(f) || f <= 0:
		return 0
	case f >= math.MaxInt32:
		return math.MaxInt32
	default:
		return int32(f)
	}
}

// materialQuantity is CCP's per-job material formula:
// max(runs, ceil(round(base * runs * modifiers, 2))). The round to two
// decimals comes first so float noise (1234.0000000001) does not ceil up
// to an extra unit.
func materialQuantity(base int32, runs int32, modifier float64) int32 {
	raw := float64(base) * float64(runs) * modifier
	q := floatToInt32(math.Ceil(math.Round(raw*100) / 100))
	if q < runs {
		q = runs
	}
	return q
}
