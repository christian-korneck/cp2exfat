package exfat

import (
	"testing"
	"time"
)

func TestClampTime(t *testing.T) {
	inRange := time.Date(2001, 2, 3, 4, 5, 6, 789_000_000, time.UTC)
	tests := []struct {
		in, want time.Time
		changed  bool
	}{
		{inRange, inRange, false},
		{MinTime, MinTime, false},
		{MaxTime, MaxTime, false},
		{time.Unix(0, 0), MinTime, true},
		{MinTime.Add(-time.Nanosecond), MinTime, true},
		{MaxTime.Add(time.Second), MaxTime, true},
		{time.Date(2200, 1, 1, 0, 0, 0, 0, time.UTC), MaxTime, true},
	}
	for _, tt := range tests {
		got, changed := ClampTime(tt.in)
		if !got.Equal(tt.want) || changed != tt.changed {
			t.Errorf("ClampTime(%v) = %v, %v; want %v, %v", tt.in, got, changed, tt.want, tt.changed)
		}
	}
}
