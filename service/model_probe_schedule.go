package service

import (
	"strconv"
	"strings"
	"time"
)

const minutesPerDay = 24 * 60

// ParseProbeClock parses a local "HH:MM" into minutes after midnight.
func ParseProbeClock(value string) (int, bool) {
	hours, minutes, found := strings.Cut(strings.TrimSpace(value), ":")
	if !found || len(minutes) != 2 {
		return 0, false
	}
	h, err := strconv.Atoi(hours)
	if err != nil || h < 0 || h > 23 {
		return 0, false
	}
	m, err := strconv.Atoi(minutes)
	if err != nil || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

// probeWindow returns the window bounds in minutes; an end at or before the
// start crosses midnight, so equal values cover the whole day.
func probeWindow(windowStart string, windowEnd string) (int, int) {
	start, _ := ParseProbeClock(windowStart)
	end, _ := ParseProbeClock(windowEnd)
	if end <= start {
		end += minutesPerDay
	}
	return start, end
}

func probeMidnight(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
}

// LatestProbeSlot returns the most recent scheduled run time at or before now.
// Runs start when the window opens and repeat every interval until it closes.
func LatestProbeSlot(now time.Time, intervalMinutes int, windowStart string, windowEnd string) (time.Time, bool) {
	interval := max(1, intervalMinutes)
	start, end := probeWindow(windowStart, windowEnd)
	midnight := probeMidnight(now)
	nowMinutes := int(now.Sub(midnight) / time.Minute)
	// The window that opened yesterday may still be open after midnight.
	for _, dayOffset := range []int{0, -1} {
		windowOpen := dayOffset*minutesPerDay + start
		windowClose := dayOffset*minutesPerDay + end
		if nowMinutes < windowOpen {
			continue
		}
		last := min(nowMinutes, windowClose-1)
		slot := windowOpen + (last-windowOpen)/interval*interval
		return midnight.Add(time.Duration(slot) * time.Minute), true
	}
	return time.Time{}, false
}

// NextProbeSlot returns the first scheduled run time strictly after now.
func NextProbeSlot(now time.Time, intervalMinutes int, windowStart string, windowEnd string) time.Time {
	interval := max(1, intervalMinutes)
	start, end := probeWindow(windowStart, windowEnd)
	midnight := probeMidnight(now)
	nowMinutes := float64(now.Sub(midnight)) / float64(time.Minute)
	for _, dayOffset := range []int{-1, 0, 1} {
		windowOpen := dayOffset*minutesPerDay + start
		windowClose := dayOffset*minutesPerDay + end
		slots := 0
		if nowMinutes >= float64(windowOpen) {
			slots = int((nowMinutes-float64(windowOpen))/float64(interval)) + 1
		}
		candidate := windowOpen + slots*interval
		if candidate < windowClose && float64(candidate) > nowMinutes {
			return midnight.Add(time.Duration(candidate) * time.Minute)
		}
	}
	return midnight.Add(time.Duration(minutesPerDay+start) * time.Minute)
}

// ProbeRoundDue reports the slot to run now, if any: the latest slot must be
// newer than the last round and still within one interval, so a server that
// was down does not replay old slots.
func ProbeRoundDue(now time.Time, intervalMinutes int, windowStart string, windowEnd string, lastRoundAt int64) (time.Time, bool) {
	slot, ok := LatestProbeSlot(now, intervalMinutes, windowStart, windowEnd)
	if !ok || slot.Unix() <= lastRoundAt {
		return time.Time{}, false
	}
	if now.Sub(slot) >= time.Duration(max(1, intervalMinutes))*time.Minute {
		return time.Time{}, false
	}
	return slot, true
}
