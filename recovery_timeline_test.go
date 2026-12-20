package main

import (
	"testing"
	"time"
)

func TestRecoveryTimelineCoverageAndDrag(t *testing.T) {
	start := time.Date(2026, 12, 19, 0, 0, 0, 0, time.FixedZone("BRT", -3*3600))
	window := timelineWindow(start.Add(23*time.Hour + 50*time.Minute))
	if !window.start.Equal(start) || !window.end.Equal(start.AddDate(0, 0, 2)) {
		t.Fatalf("incorrect timeline: %+v", window)
	}
	frames := int64(archiveFrames)
	length := frameDuration(frames)
	anchor := start.Add(-time.Second)
	spans := timelineCoverage(window, []archiveSegment{
		{start: anchor, frames: frames},
		{start: anchor.Add(length), frames: frames},
		{start: start.Add(time.Hour), frames: frames},
	})
	if len(spans) != 2 || !spans[0].start.Equal(start) || !spans[0].end.Equal(anchor.Add(2*length)) ||
		!spans[1].start.Equal(start.Add(time.Hour)) {
		t.Fatalf("incorrect availability or gap: %+v", spans)
	}
	const width = 2880 // one pixel per minute over two days
	before := window.minuteAt(23*60+50, width)
	after := window.minuteAt(24*60+5, width)
	period := timelineSelection(after, before, window.end)
	if period.start.Day() != 19 || period.end.Day() != 20 || period.end.Sub(period.start) != 15*time.Minute ||
		window.pixelAt(period.end, width) != 1445 {
		t.Fatalf("reverse drag over midnight: %+v", period)
	}
	limited := timelineSelection(before, after, start.AddDate(0, 0, 1).Add(2*time.Second))
	if !limited.end.Equal(start.AddDate(0, 0, 1)) {
		t.Fatalf("drag should stop at the current minute: %+v", limited)
	}
}
