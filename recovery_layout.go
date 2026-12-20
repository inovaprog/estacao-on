package main

import (
	"errors"
	"fmt"
	"time"
)

// Shared logical-pixel geometry keeps the native controls and painted labels
// aligned at all supported Windows DPI scales.
type recoveryLayout struct {
	Bounds, Header, Subheading, ShortcutLabel, Card, Duration, Status, Generate, Close uiRect
	TimelineTitle, TimelineTrack, TimelineLabels                                       uiRect
	Shortcuts                                                                          [3]uiRect
	ColumnLabels                                                                       [3]uiRect
	RowLabels                                                                          [2]uiRect
	Fields                                                                             [2][3]uiRect
}

func recoveryGeometry() recoveryLayout {
	return recoveryLayout{
		Bounds: uiRect{0, 0, 608, 548},
		Header: uiRect{24, 17, 560, 35}, Subheading: uiRect{25, 53, 558, 25},
		ShortcutLabel: uiRect{24, 90, 88, 32},
		Shortcuts:     [3]uiRect{{113, 87, 145, 35}, {270, 87, 145, 35}, {427, 87, 157, 35}},
		Card:          uiRect{24, 138, 560, 190},
		ColumnLabels:  [3]uiRect{{142, 151, 190, 20}, {344, 151, 102, 20}, {456, 151, 105, 20}},
		RowLabels:     [2]uiRect{{42, 175, 86, 36}, {42, 232, 86, 36}},
		Fields: [2][3]uiRect{
			{{142, 175, 190, 35}, {344, 175, 102, 35}, {456, 175, 105, 35}},
			{{142, 232, 190, 35}, {344, 232, 102, 35}, {456, 232, 105, 35}},
		},
		Duration:       uiRect{41, 283, 526, 31},
		TimelineTitle:  uiRect{24, 338, 560, 19},
		TimelineTrack:  uiRect{24, 363, 560, 26},
		TimelineLabels: uiRect{24, 394, 560, 19},
		Status:         uiRect{24, 420, 560, 64},
		Generate:       uiRect{24, 492, 420, 40}, Close: uiRect{456, 492, 128, 40},
	}
}

func recentRecoveryRange(now time.Time, duration time.Duration) (time.Time, time.Time) {
	// Allow a few seconds for the MP3 encoder to produce its latest frames.
	end := now.Add(-5 * time.Second).Truncate(time.Minute)
	return end.Add(-duration), end
}

func recoveryShortcutEnd(from time.Time, duration time.Duration) time.Time {
	if from.IsZero() {
		return time.Time{}
	}
	return from.Add(duration)
}

func recoveryRangeError(from, to, now time.Time) error {
	if from.IsZero() || to.IsZero() {
		return errors.New("Selecione o dia, a hora e o minuto de início e fim.")
	}
	if !to.After(from) {
		return errors.New("O fim precisa ser posterior ao início.")
	}
	if from.Before(now.Add(-archiveRetention)) {
		return errors.New("Escolha um início dentro dos últimos 30 dias.")
	}
	if to.After(now) {
		return errors.New("O horário final não pode estar no futuro.")
	}
	return nil
}
func recoveryDurationLabel(from, to time.Time) string {
	if !to.After(from) {
		return "Duração: —"
	}
	total := int(to.Sub(from) / time.Minute)
	if total >= 24*60 {
		days, hrs, mins := total/1440, total/60%24, total%60
		if days == 1 {
			return fmt.Sprintf("Duração: 1 dia, %02dh %02dmin", hrs, mins)
		}
		return fmt.Sprintf("Duração: %d dias, %02dh %02dmin", days, hrs, mins)
	}
	if hours := total / 60; hours > 0 {
		return fmt.Sprintf("Duração: %dh %02dmin", hours, total%60)
	}
	if total == 1 {
		return "Duração: 1 minuto"
	}
	return fmt.Sprintf("Duração: %d minutos", total)
}
