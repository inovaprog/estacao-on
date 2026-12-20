//go:build windows

package main

import (
	"math"
	"time"
	"unsafe"
)

var (
	pSetCapture     = user32.NewProc("SetCapture")
	pReleaseCapture = user32.NewProc("ReleaseCapture")
)

const (
	wmRecoveryMove        = 0x0200
	wmRecoveryDown        = 0x0201
	wmRecoveryUp          = 0x0202
	wmRecoveryCaptureLost = 0x0215
)

type recoveryTimeline struct {
	window timeSpan
	audio  []timeSpan
	err    error
}

func (d *recoverDialog) refreshTimeline() {
	start := d.readMoment(0)
	if start.IsZero() || d.dragging {
		return
	}
	window := timelineWindow(start)
	select {
	case loaded := <-d.timelineResult:
		d.timelineBusy = false
		d.timelineData = loaded
		d.invalidateTimeline()
	default:
	}
	if d.timelineBusy || (window == d.timelineData.window && time.Since(d.timelineChecked) < 5*time.Second) {
		return
	}
	d.timelineBusy = true
	d.timelineChecked = time.Now()
	store, result := d.n.c.radio.store, d.timelineResult
	go func() {
		segments, err := store.inventory(window.start, window.end, false)
		result <- recoveryTimeline{window: window, audio: timelineCoverage(window, segments), err: err}
	}()
}

func (d *recoverDialog) invalidateTimeline() {
	g := d.layout
	rect := d.n.rect(g.TimelineTitle.X, g.TimelineTitle.Y, g.TimelineTitle.W, g.TimelineLabels.bottom()-g.TimelineTitle.Y)
	pInvalidateRect.Call(d.hwnd, uintptr(unsafe.Pointer(&rect)), 0)
}

func (d *recoverDialog) timelineMouse(message uint32, l uintptr) bool {
	track := d.layout.TimelineTrack
	x := int(math.Round(float64(int16(l&0xffff)) / d.n.dpi))
	y := int(math.Round(float64(int16(l>>16&0xffff)) / d.n.dpi))
	if message == wmRecoveryDown {
		if d.busy || x < track.X || x >= track.right() || y < track.Y || y >= track.bottom() {
			return false
		}
		start := d.readMoment(0)
		if start.IsZero() {
			return false
		}
		d.dragWindow = timelineWindow(start)
		d.dragStart = d.dragWindow.minuteAt(x-track.X, track.W)
		d.dragging = true
		pSetCapture.Call(d.hwnd)
		return true
	}
	if !d.dragging {
		return false
	}
	if message == wmRecoveryCaptureLost {
		d.dragging = false
		d.invalidateTimeline()
		return true
	}
	if message == wmRecoveryMove || message == wmRecoveryUp {
		period := timelineSelection(d.dragStart, d.dragWindow.minuteAt(x-track.X, track.W), time.Now())
		if period.end.After(period.start) {
			d.setting = true
			d.setMoment(0, period.start)
			d.setMoment(1, period.end)
			d.setting = false
			d.selectionChanged()
		}
		if message == wmRecoveryUp {
			d.dragging = false
			pReleaseCapture.Call()
			d.refreshTimeline()
			d.invalidateTimeline()
		}
		return true
	}
	return false
}

func (d *recoverDialog) paintTimeline(dc uintptr) {
	n, g := d.n, d.layout
	start, end := d.readMoment(0), d.readMoment(1)
	if start.IsZero() {
		return
	}
	window := timelineWindow(start)
	if d.dragging {
		window = d.dragWindow
	}
	label := "Arraste na linha do tempo · verde indica áudio gravado"
	if window != d.timelineData.window {
		label = "Carregando linha do tempo..."
	} else if d.timelineData.err != nil {
		label = "Linha do tempo indisponível. Confira a pasta de gravações."
	}
	n.labelRect(dc, label, g.TimelineTitle, n.small, secondary, 0)
	track := g.TimelineTrack
	n.fill(dc, track.X, track.Y, track.W, track.H, trackBg)
	if window == d.timelineData.window {
		for _, span := range d.timelineData.audio {
			left, right := window.pixelAt(span.start, track.W), window.pixelAt(span.end, track.W)
			n.fill(dc, track.X+left, track.Y+3, min(track.W-left, max(1, right-left)), track.H-6, green)
		}
	}
	if end.After(start) && end.After(window.start) && start.Before(window.end) {
		left, right := window.pixelAt(start, track.W), window.pixelAt(end, track.W)
		x, width := track.X+left, max(1, right-left)
		n.fill(dc, x, track.Y, width, 2, ink)
		n.fill(dc, x, track.bottom()-2, width, 2, ink)
		n.fill(dc, x, track.Y, 1, track.H, ink)
		n.fill(dc, x+width-1, track.Y, 1, track.H, ink)
	}
	dates := [3]time.Time{window.start, window.start.AddDate(0, 0, 1), window.end}
	for i, at := range dates {
		label := at.Format("02/01 00h")
		width := 94
		offset := window.pixelAt(at, track.W)
		x := track.X + min(max(offset-width/2, 0), track.W-width)
		align := []uintptr{0, 1, 2}[i]
		n.label(dc, label, x, g.TimelineLabels.Y, width, g.TimelineLabels.H, n.small, secondary, align)
	}
}
