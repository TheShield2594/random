package main

import (
	"fmt"
	"strings"
)

const (
	traceWidth = 320
	floor      = 34
	edge       = 8
	spike      = 9
	maxSpikes  = 14
)

// writeTrace draws beats as a heart monitor would.
func writeTrace(out *strings.Builder, days []int, due *int, today int) {
	var shown []int
	for i, day := range days {
		if (i == 0 || day != days[i-1]) && day <= today {
			shown = append(shown, day)
		}
	}
	shown = shown[max(0, len(shown)-maxSpikes):]
	start := today - 14
	if len(shown) > 0 {
		start = min(start, shown[0])
	}
	x := func(day int) int { return edge + (day-start)*(traceWidth-2*edge)/max(1, today-start) }
	xs := make([]int, len(shown))
	// Spread out spikes that would overlap: leftwards from the right edge, then back.
	limit := traceWidth - edge
	for i := len(shown) - 1; i >= 0; i-- {
		xs[i] = min(x(shown[i]), limit)
		limit = xs[i] - spike
	}
	least := edge
	for i := range xs {
		xs[i] = max(xs[i], least)
		least = xs[i] + spike
	}
	fmt.Fprintf(out, `<svg class="trace" viewBox="0 0 %d 48" preserveAspectRatio="none" aria-hidden="true"><path class="beats" d="M0 %d`, traceWidth, floor)
	last := 0
	for _, at := range xs {
		fmt.Fprintf(out, "H%dl2 3 2-29 2 36 2-10", at-4)
		last = at + 4
	}
	flat := traceWidth
	if due != nil && *due < today && len(xs) > 0 {
		flat = max(last, x(*due))
	}
	fmt.Fprintf(out, `H%d"/>`, flat)
	if flat < traceWidth {
		fmt.Fprintf(out, `<path class="late" d="M%d %dH%d"/>`, flat, floor, traceWidth)
	}
	out.WriteString("</svg>")
}
