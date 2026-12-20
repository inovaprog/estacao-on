package main

import (
	"testing"
	"time"
)

func TestRecoveryLayout(t *testing.T) {
	g := recoveryGeometry()
	controls := []uiRect{g.Header, g.Subheading, g.ShortcutLabel, g.Card, g.TimelineTitle, g.TimelineTrack, g.TimelineLabels, g.Status, g.Generate, g.Close}
	controls = append(controls, g.Shortcuts[:]...)
	for _, r := range controls {
		if !r.within(g.Bounds) {
			t.Fatalf("outside window: %+v", r)
		}
	}
	var cardChildren []uiRect
	cardChildren = append(cardChildren, g.ColumnLabels[:]...)
	cardChildren = append(cardChildren, g.RowLabels[:]...)
	for _, row := range g.Fields {
		cardChildren = append(cardChildren, row[:]...)
	}
	cardChildren = append(cardChildren, g.Duration)
	for i, a := range cardChildren {
		if !a.within(g.Card) {
			t.Fatalf("outside card: %+v", a)
		}
		for _, b := range cardChildren[i+1:] {
			if a.X < b.right() && a.right() > b.X && a.Y < b.bottom() && a.bottom() > b.Y {
				t.Fatalf("overlapping rectangles: %+v %+v", a, b)
			}
		}
	}
	if g.Status.bottom() > g.Generate.Y || g.Generate.right() > g.Close.X || g.Shortcuts[2].right() > g.Bounds.W {
		t.Fatal("footer or shortcuts overlap")
	}
	if g.Card.bottom() > g.TimelineTitle.Y || g.TimelineTitle.bottom() > g.TimelineTrack.Y || g.TimelineTrack.bottom() > g.TimelineLabels.Y || g.TimelineLabels.bottom() > g.Status.Y {
		t.Fatal("timeline overlaps adjacent controls")
	}
}

func TestDefaultRecoveryRangeAcrossMidnight(t *testing.T) {
	zone := time.FixedZone("BRT", -3*60*60)
	now := time.Date(2026, time.December, 19, 0, 1, 3, 0, zone)
	for _, duration := range []time.Duration{15 * time.Minute, time.Hour, 2 * time.Hour} {
		from, to := recentRecoveryRange(now, duration)
		if from.Day() != 18 || to.Day() != 19 || to.Hour() != 0 || to.Minute() != 0 || to.Second() != 0 || to.Sub(from) != duration {
			t.Fatalf("bad recent range: %s to %s", from, to)
		}
		if err := recoveryRangeError(from, to, now); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRecoveryShortcutsUseSelectedStart(t *testing.T) {
	zone := time.FixedZone("BRT", -3*60*60)
	from := time.Date(2026, time.December, 19, 9, 30, 0, 0, zone)
	for _, tc := range []struct {
		duration time.Duration
		end      string
	}{
		{15 * time.Minute, "09:45"}, {time.Hour, "10:30"}, {2 * time.Hour, "11:30"},
	} {
		if got := recoveryShortcutEnd(from, tc.duration).Format("15:04"); got != tc.end {
			t.Fatalf("shortcut %s: got %s, want %s", tc.duration, got, tc.end)
		}
	}
	late := time.Date(2026, time.December, 19, 23, 50, 0, 0, zone)
	end := recoveryShortcutEnd(late, 15*time.Minute)
	if got := end.Format("02/01 15:04"); got != "20/12 00:05" {
		t.Fatalf("shortcut across midnight: %s", got)
	}
	if err := recoveryRangeError(late, end, late.Add(time.Minute)); err == nil {
		t.Fatal("shortcut allowed exporting a future interval")
	}
	if !recoveryShortcutEnd(time.Time{}, time.Hour).IsZero() {
		t.Fatal("shortcut calculated a finish without a start")
	}
}

func TestRecoveryRangeAndDuration(t *testing.T) {
	now := time.Date(2026, time.December, 19, 18, 0, 0, 0, time.UTC)
	cases := []struct {
		from, to time.Time
		valid    bool
	}{
		{now.Add(-time.Hour), now, true},
		{now.Add(-archiveRetention), now, true},
		{now.Add(-archiveRetention - time.Minute), now, false},
		{now, now, false}, {now, now.Add(time.Minute), false},
		{now, now.Add(-time.Minute), false}, {time.Time{}, now, false},
	}
	for _, c := range cases {
		if valid := recoveryRangeError(c.from, c.to, now) == nil; valid != c.valid {
			t.Fatalf("unexpected validation: %+v", c)
		}
	}
	for _, c := range []struct {
		duration time.Duration
		want     string
	}{
		{15 * time.Minute, "Duração: 15 minutos"}, {time.Minute, "Duração: 1 minuto"},
		{time.Hour + 5*time.Minute, "Duração: 1h 05min"},
		{25 * time.Hour, "Duração: 1 dia, 01h 00min"},
		{48 * time.Hour, "Duração: 2 dias, 00h 00min"},
	} {
		if actual := recoveryDurationLabel(now.Add(-c.duration), now); actual != c.want {
			t.Fatalf("duration %v: %s", c.duration, actual)
		}
	}
}
