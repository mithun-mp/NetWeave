package netintel

import (
	"math"
	"time"
)

// CalculateRateBps computes host-wide throughput in bits/second from two unsigned byte counters
// over an actual monotonic elapsed duration (ATV-01, ATV-02, ATV-03).
//
// Rules:
//   - elapsed <= 0 or NaN/Inf -> returns (nil, false) (never divides by zero).
//   - cur < prev (counter reset/wrap) -> returns (nil, true) so caller re-baselines safely
//     without emitting negative or artificially huge spikes.
//   - Computes unsigned delta BEFORE converting to float64 bits/sec.
func CalculateRateBps(prev, cur uint64, elapsed time.Duration) (bps *float64, delta uint64, reset bool) {
	if elapsed <= 0 {
		return nil, 0, false
	}
	if cur < prev {
		return nil, 0, true
	}
	d := cur - prev
	secs := elapsed.Seconds()
	if secs <= 0 || math.IsNaN(secs) || math.IsInf(secs, 0) {
		return nil, 0, false
	}
	rate := (float64(d) * 8.0) / secs
	if math.IsNaN(rate) || math.IsInf(rate, 0) || rate < 0 {
		return nil, 0, false
	}
	return &rate, d, false
}
