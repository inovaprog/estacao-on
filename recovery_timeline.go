package main

import "time"

type timeSpan struct {
	start, end time.Time
}

func timelineWindow(from time.Time) timeSpan {
	local := from.Location()
	start := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, local)
	return timeSpan{start, start.AddDate(0, 0, 2)}
}

func timelineCoverage(window timeSpan, segments []archiveSegment) []timeSpan {
	var spans []timeSpan
	for _, segment := range segments {
		start, end := segment.start, segment.end()
		if start.Before(window.start) {
			start = window.start
		}
		if end.After(window.end) {
			end = window.end
		}
		if !end.After(start) {
			continue
		}
		if n := len(spans); n > 0 && start.Sub(spans[n-1].end) <= time.Nanosecond {
			if end.After(spans[n-1].end) {
				spans[n-1].end = end
			}
		} else {
			spans = append(spans, timeSpan{start, end})
		}
	}
	return spans
}

func (s timeSpan) minuteAt(pixel, width int) time.Time {
	offset := time.Duration(min(max(pixel, 0), width)) * s.end.Sub(s.start) / time.Duration(width)
	return s.start.Add(offset.Round(time.Minute))
}

func (s timeSpan) pixelAt(at time.Time, width int) int {
	if !at.After(s.start) {
		return 0
	}
	if !at.Before(s.end) {
		return width
	}
	return int(at.Sub(s.start) * time.Duration(width) / s.end.Sub(s.start))
}

func timelineSelection(first, last, now time.Time) timeSpan {
	if last.Before(first) {
		first, last = last, first
	}
	limit := now.Truncate(time.Minute)
	if last.After(limit) {
		last = limit
	}
	return timeSpan{first, last}
}
