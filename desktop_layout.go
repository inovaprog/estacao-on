package main

type uiRect struct{ X, Y, W, H int }

func (r uiRect) right() int  { return r.X + r.W }
func (r uiRect) bottom() int { return r.Y + r.H }
func (r uiRect) within(b uiRect) bool {
	return r.X >= b.X && r.Y >= b.Y && r.right() <= b.right() && r.bottom() <= b.bottom()
}

type desktopLayout struct {
	Top, Header, Left, Right, RecordPanel, Footer                                                     uiRect
	Settings, Theme, Clock, Stream, Stop, Message, Recover, Source, Elapsed, Disk                     uiRect
	InputBlock, InputL, InputR, Scale, GainLabel, GainValue, Slider, Reset, Minus, Plus, Output, Clip uiRect
}

func desktopGeometry(w, h int) desktopLayout {
	const margin, gap = 22, 14
	lw := w * 31 / 100
	if lw < 270 {
		lw = 270
	}
	if lw > 385 {
		lw = 385
	}
	cy := 94
	ch := h - cy - 31
	if ch > 414 {
		cy += (ch - 414) / 2
		ch = 414
	}
	if ch < 330 {
		ch = 330
	}
	l := uiRect{margin, cy, lw, (ch - gap) / 2}
	p := uiRect{margin, l.bottom() + gap, lw, ch - l.H - gap}
	r := uiRect{l.right() + gap, cy, w - l.right() - gap - margin, ch}
	lx, li := l.X+16, l.W-32
	rx, ri := r.X+18, r.W-36
	mh := 118
	if ch < 340 {
		mh = 106
	}
	meter := uiRect{rx, cy + 48, ri, mh}
	gainY := meter.bottom() + 18
	sliderY := gainY + 40
	outY := r.bottom() - 49
	if ch > 350 {
		gainY += (ch - 350) / 3
		sliderY = gainY + 42
	}
	return desktopLayout{
		Top: uiRect{0, 0, w, 45}, Header: uiRect{margin, cy - 43, w - 2*margin, 38},
		Settings: uiRect{w - 166, 7, 143, 31}, Theme: uiRect{w - 285, 7, 109, 31},
		Clock: uiRect{w - 196, cy - 43, 174, 38},
		Left:  l, Right: r, RecordPanel: p, Footer: uiRect{margin, h - 25, w - 2*margin, 19},
		Elapsed: uiRect{l.right() - 103, l.Y + 12, 87, 20},
		Stream:  uiRect{lx, l.bottom() - 51, li, 36}, Stop: uiRect{lx, l.bottom() - 51, li, 36},
		Message: uiRect{lx + 47, l.Y + 76, li - 47, 23},
		Recover: uiRect{lx, p.bottom() - 75, li, 35}, Disk: uiRect{lx, p.bottom() - 33, li, 21},
		Source:     uiRect{rx + 76, r.Y + 11, ri - 76, 27},
		InputBlock: meter, InputL: uiRect{rx + 29, meter.Y + 31, ri - 94, 22},
		InputR:    uiRect{rx + 29, meter.Y + 61, ri - 94, 22},
		Scale:     uiRect{rx + 29, meter.bottom() - 20, ri - 94, 18},
		GainLabel: uiRect{rx, gainY, ri - 211, 29}, GainValue: uiRect{r.right() - 129, gainY - 3, 111, 33},
		Reset: uiRect{r.right() - 219, gainY, 83, 29},
		Minus: uiRect{rx, sliderY, 34, 33}, Plus: uiRect{rx + ri - 34, sliderY, 34, 33},
		Slider: uiRect{rx + 45, sliderY, ri - 90, 31},
		Output: uiRect{rx, outY, ri, 42}, Clip: uiRect{rx + ri - 200, outY, 200, 19},
	}
}

type desktopChanges struct{ Controls, Header, Session, Gain, Meters, Recording bool }

func desktopDiff(old, next Status) desktopChanges {
	controls := old.Running != next.Running || old.AutoActive != next.AutoActive || old.AutoStart != next.AutoStart || old.AutoConfigured != next.AutoConfigured || old.DestinationConfigured != next.DestinationConfigured || old.FFmpegFound != next.FFmpegFound || old.PreferredDevice != next.PreferredDevice
	return desktopChanges{Controls: controls, Header: old.Running != next.Running || old.Mode != next.Mode || old.Connected != next.Connected || old.AutoActive != next.AutoActive, Session: controls || old.Message != next.Message || old.Connected != next.Connected, Gain: old.Gain != next.Gain, Meters: old.Input != next.Input || old.Output != next.Output || old.Running != next.Running || old.Capturing != next.Capturing || old.Clipping != next.Clipping, Recording: old.Recording != next.Recording || old.RecordMessage != next.RecordMessage}
}
