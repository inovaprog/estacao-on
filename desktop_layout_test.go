package main

import "testing"

func TestAudioMeterChangesDoNotRefreshControls(t *testing.T) {
	old := Status{Running: true, Mode: "stream", Connected: true, FFmpegFound: true, Gain: 6, Input: silentLevel(), Output: silentLevel()}
	next := old
	next.Input = Level{Left: -39.5, Right: -40, PeakLeft: -28, PeakRight: -29}
	next.Output = Level{Left: -33.5, Right: -34, PeakLeft: -22, PeakRight: -23}
	d := desktopDiff(old, next)
	if !d.Meters || d.Controls || d.Header || d.Session || d.Gain {
		t.Fatalf("meter change should paint only meters: %+v", d)
	}
	next = old
	next.Running = false
	d = desktopDiff(old, next)
	if !d.Controls || !d.Header || !d.Session || !d.Meters {
		t.Fatalf("session transition should update controls: %+v", d)
	}
	next = old
	next.Gain = 9
	d = desktopDiff(old, next)
	if !d.Gain || d.Controls || d.Header || d.Session {
		t.Fatalf("gain change should only update gain: %+v", d)
	}
}

func TestDesktopGeometry(t *testing.T) {
	for _, size := range [][2]int{{844, 460}, {1000, 480}, {1080, 520}, {1366, 768}, {1920, 1080}} {
		g := desktopGeometry(size[0], size[1])
		client := uiRect{0, 0, size[0], size[1]}
		if !g.Left.within(client) || !g.Right.within(client) || g.Left.right() >= g.Right.X || !g.RecordPanel.within(client) || !g.Recover.within(g.RecordPanel) || g.Left.bottom() >= g.RecordPanel.Y {
			t.Fatalf("invalid layout %v: %+v", size, g)
		}
		for _, r := range []uiRect{g.Stream, g.Stop, g.Message, g.Elapsed} {
			if !r.within(g.Left) {
				t.Fatalf("left control exceeds card %v: %+v", size, r)
			}
		}
		for _, r := range []uiRect{g.Source, g.InputBlock, g.InputL, g.InputR, g.Scale, g.Slider, g.GainLabel, g.GainValue, g.Reset, g.Minus, g.Plus, g.Output, g.Clip} {
			if !r.within(g.Right) {
				t.Fatalf("right control exceeds card %v: %+v", size, r)
			}
		}
	}
}

func TestRecordingStateDoesNotRefreshSourceControls(t *testing.T) {
	old := Status{Running: true, Connected: true}
	next := old
	next.Recording = true
	next.RecordMessage = "Gravando"
	diff := desktopDiff(old, next)
	if !diff.Recording || diff.Controls || diff.Header || diff.Session || diff.Meters {
		t.Fatalf("record status should update only recording card: %+v", diff)
	}
}
