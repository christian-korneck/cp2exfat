package exfat

import "time"

// The range of timestamps exFAT can store. Timestamps are stored as a date
// with a 7-bit year offset from 1980; Linux clamps anything outside this
// range silently.
var (
	MinTime = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)
	MaxTime = time.Date(2107, 12, 31, 23, 59, 59, 0, time.UTC)
)

// ClampTime returns t limited to the range exFAT can store, and whether it
// had to be changed. Precision (10 ms for modification times) is not
// considered: every file system rounds to its own resolution.
func ClampTime(t time.Time) (time.Time, bool) {
	switch {
	case t.Before(MinTime):
		return MinTime, true
	case t.After(MaxTime):
		return MaxTime, true
	}
	return t, false
}
