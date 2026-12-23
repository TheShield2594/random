package main

import (
	"fmt"
	"slices"
	"time"
)

// A day is a whole local calendar day, counted from 1 January 1970.

const daySecs = 86_400

func offsetAt(zone *time.Location, at int64) int64 {
	_, offset := time.Unix(at, 0).In(zone).Zone()
	return int64(offset)
}

func dayOf(at int64, zone *time.Location) int {
	local := at + offsetAt(zone, at)
	day := local / daySecs
	if local%daySecs < 0 {
		day--
	}
	return int(day)
}

// noon is midday on a local day, as Unix seconds.
func noon(day int, zone *time.Location) int64 {
	local := int64(day)*daySecs + daySecs/2
	return local - offsetAt(zone, local)
}

func date(day int) time.Time { return time.Unix(int64(day)*daySecs, 0).UTC() }
func iso(day int) string     { return date(day).Format("2006-01-02") }
func long(day int) string    { return date(day).Format("Mon 2 Jan 2006") }
func stamp(at int64) string  { return time.Unix(at, 0).UTC().Format(time.RFC3339) }

func parseDay(text string) (int, bool) {
	t, err := time.Parse("2006-01-02", text)
	if err != nil {
		return 0, false
	}
	return int(t.Unix() / daySecs), true
}

func span(n int) string {
	switch {
	case n == 1:
		return "1 day"
	case n < 60:
		return fmt.Sprintf("%d days", n)
	case n < 730:
		return fmt.Sprintf("%d months", (n+15)/30)
	default:
		return fmt.Sprintf("%d years", (n+182)/365)
	}
}

func ago(n int) string {
	switch {
	case n <= 0:
		return "today"
	case n == 1:
		return "yesterday"
	default:
		return span(n) + " ago"
	}
}

func everyDays(n int) string {
	switch n {
	case 1:
		return "every day"
	case 7:
		return "every week"
	default:
		return "every " + span(n)
	}
}

// reading says where a thing is in its rhythm. The pointers are nil when Pulse can't tell yet.
type reading struct {
	state             string
	since, every, due *int
}

// gaps lists the days between beats, leaving out repeats on one day. days is ascending.
func gaps(days []int) []int {
	var out []int
	for i := 1; i < len(days); i++ {
		if gap := days[i] - days[i-1]; gap > 0 {
			out = append(out, gap)
		}
	}
	return out
}

// learned is the median of the last 8 gaps, or nil with fewer than 2.
func learned(days []int) *int {
	all := gaps(days)
	if len(all) < 2 {
		return nil
	}
	recent := all[max(0, len(all)-8):]
	slices.Sort(recent)
	mid := len(recent) / 2
	median := recent[mid]
	if len(recent)%2 == 0 {
		median = (recent[mid-1] + recent[mid] + 1) / 2
	}
	return &median
}

func readRhythm(days []int, chosen *int, today int) reading {
	every := chosen
	if every == nil {
		every = learned(days)
	}
	if len(days) == 0 {
		return reading{state: "learning", every: every}
	}
	since := max(0, today-days[len(days)-1])
	if every == nil {
		return reading{state: "learning", since: &since}
	}
	slack := 0
	if chosen == nil {
		slack = *every / 4
	}
	state := "steady"
	if since > *every+slack {
		state = "overdue"
	} else if since >= *every-*every/5 {
		state = "soon"
	}
	due := today - since + *every
	return reading{state, &since, every, &due}
}
