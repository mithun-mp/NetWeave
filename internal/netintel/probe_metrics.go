package netintel

import (
	"math"
	"time"
)

// UpdateSRTT applies the frozen EWMA smoothed RTT formula (alpha=0.25, ATV-04):
//   - First valid sample initializes SRTT = sampleMs.
//   - Subsequent valid samples: SRTT_new = 0.75 * SRTT_old + 0.25 * R_new.
//
// Negative, NaN, or Inf inputs are rejected.
func UpdateSRTT(prevMs *float64, sampleMs float64) (float64, bool) {
	if math.IsNaN(sampleMs) || math.IsInf(sampleMs, 0) || sampleMs < 0 {
		return 0, false
	}
	if prevMs == nil {
		return sampleMs, true
	}
	if math.IsNaN(*prevMs) || math.IsInf(*prevMs, 0) || *prevMs < 0 {
		return sampleMs, true
	}
	return 0.75*(*prevMs) + 0.25*sampleMs, true
}

// UpdateJitterRFC3550 applies the RFC 3550-adapted delay variation formula (ATV-04):
//   - D = |R_current - R_previous|
//   - J_new = J_old + (D - J_old) / 16
//
// Caller passes prevJitter=nil on the 2nd valid latency sample (initializing J_old=0 -> D/16).
// Note: this is a TCP-connect delay variation estimate, NOT native RTP jitter.
func UpdateJitterRFC3550(prevJitter *float64, prevRTTMs, curRTTMs float64) (float64, bool) {
	if math.IsNaN(prevRTTMs) || math.IsInf(prevRTTMs, 0) || prevRTTMs < 0 ||
		math.IsNaN(curRTTMs) || math.IsInf(curRTTMs, 0) || curRTTMs < 0 {
		return 0, false
	}
	old := 0.0
	if prevJitter != nil && !math.IsNaN(*prevJitter) && !math.IsInf(*prevJitter, 0) && *prevJitter >= 0 {
		old = *prevJitter
	}
	d := math.Abs(curRTTMs - prevRTTMs)
	return old + (d-old)/16.0, true
}

// CalculateFailureRatePct computes 100 * fail / (ok + fail) over attributable outcomes (ATV-05).
// An empty window returns nil (unknown), NEVER 0%.
func CalculateFailureRatePct(okCount, failCount int) *float64 {
	if okCount < 0 || failCount < 0 {
		return nil
	}
	total := okCount + failCount
	if total == 0 {
		return nil
	}
	rate := 100.0 * float64(failCount) / float64(total)
	return &rate
}

type windowOutcome struct {
	seq         uint64
	success     bool
	completedAt time.Time
}

// outcomeWindow maintains a bounded window of attributable completed probe outcomes
// ordered by dispatch sequence so out-of-order completions never corrupt streaks.
type outcomeWindow struct {
	cap   int
	items []windowOutcome
}

func newOutcomeWindow(capacity int) outcomeWindow {
	if capacity <= 0 {
		capacity = 20
	}
	return outcomeWindow{cap: capacity}
}

func (w *outcomeWindow) add(seq uint64, success bool, completedAt time.Time) {
	// Insert keeping items sorted ascending by dispatch sequence.
	entry := windowOutcome{seq: seq, success: success, completedAt: completedAt}
	pos := len(w.items)
	for i := 0; i < len(w.items); i++ {
		if w.items[i].seq == seq {
			return // ignore duplicate completion
		}
		if seq < w.items[i].seq {
			pos = i
			break
		}
	}
	w.items = append(w.items, windowOutcome{})
	copy(w.items[pos+1:], w.items[pos:])
	w.items[pos] = entry
	if len(w.items) > w.cap {
		// Evict oldest dispatched outcome.
		excess := len(w.items) - w.cap
		w.items = append([]windowOutcome(nil), w.items[excess:]...)
	}
}

func (w *outcomeWindow) stats() (okCount, failCount, consecFail, consecOK int) {
	for _, it := range w.items {
		if it.success {
			okCount++
		} else {
			failCount++
		}
	}
	// Streaks are measured from the highest dispatch sequence backwards.
	for i := len(w.items) - 1; i >= 0; i-- {
		if w.items[i].success {
			if consecFail > 0 {
				break
			}
			consecOK++
		} else {
			if consecOK > 0 {
				break
			}
			consecFail++
		}
	}
	return okCount, failCount, consecFail, consecOK
}
