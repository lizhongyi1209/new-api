package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func probeAt(day int, hour int, minute int) time.Time {
	return time.Date(2026, 12, day, hour, minute, 0, 0, time.UTC)
}

func TestProbeRoundDueFollowsTheDailyWindow(t *testing.T) {
	cases := []struct {
		name      string
		now       time.Time
		start     string
		end       string
		interval  int
		lastRound int64
		wantSlot  time.Time
		wantDue   bool
	}{
		{name: "before the window opens nothing runs", now: probeAt(13, 7, 30), start: "08:00", end: "00:00", interval: 60},
		{name: "at the opening minute the first slot runs", now: probeAt(13, 8, 0), start: "08:00", end: "00:00", interval: 60, wantSlot: probeAt(13, 8, 0), wantDue: true},
		{name: "mid interval runs the slot that just passed", now: probeAt(13, 10, 20), start: "08:00", end: "00:00", interval: 60, wantSlot: probeAt(13, 10, 0), wantDue: true},
		{name: "a slot already run is not repeated", now: probeAt(13, 10, 20), start: "08:00", end: "00:00", interval: 60, lastRound: probeAt(13, 10, 0).Unix()},
		{name: "after the window closes the last slot is stale", now: probeAt(14, 0, 30), start: "08:00", end: "00:00", interval: 60},
		{name: "a window crossing midnight keeps running", now: probeAt(14, 1, 5), start: "22:00", end: "02:00", interval: 60, wantSlot: probeAt(14, 1, 0), wantDue: true},
		{name: "equal start and end run all day", now: probeAt(13, 3, 10), start: "00:00", end: "00:00", interval: 60, wantSlot: probeAt(13, 3, 0), wantDue: true},
		{name: "an interval that does not divide the window adds no slot past the end", now: probeAt(13, 17, 30), start: "08:00", end: "18:00", interval: 360, lastRound: probeAt(13, 14, 0).Unix()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			slot, due := ProbeRoundDue(tc.now, tc.interval, tc.start, tc.end, tc.lastRound)
			require.Equal(t, tc.wantDue, due)
			if tc.wantDue {
				assert.Equal(t, tc.wantSlot, slot)
			}
		})
	}
}

func TestNextProbeSlot(t *testing.T) {
	cases := []struct {
		name     string
		now      time.Time
		start    string
		end      string
		interval int
		want     time.Time
	}{
		{name: "before opening waits for the opening", now: probeAt(13, 6, 30), start: "08:00", end: "00:00", interval: 60, want: probeAt(13, 8, 0)},
		{name: "inside the window waits for the next interval", now: probeAt(13, 10, 5), start: "08:00", end: "00:00", interval: 60, want: probeAt(13, 11, 0)},
		{name: "exactly on a slot points at the following one", now: probeAt(13, 11, 0), start: "08:00", end: "00:00", interval: 60, want: probeAt(13, 12, 0)},
		{name: "after the last slot waits for tomorrow", now: probeAt(13, 23, 30), start: "08:00", end: "00:00", interval: 60, want: probeAt(14, 8, 0)},
		{name: "a window crossing midnight continues after midnight", now: probeAt(14, 1, 10), start: "22:00", end: "04:00", interval: 120, want: probeAt(14, 2, 0)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, NextProbeSlot(tc.now, tc.interval, tc.start, tc.end))
		})
	}
}
