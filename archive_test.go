package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func ffmpegForTest(t *testing.T) string {
	t.Helper()
	f, e := exec.LookPath("ffmpeg")
	if e != nil {
		t.Skip("FFmpeg unavailable")
	}
	return f
}
func TestArchiveExportAcrossSegmentsAndActiveFile(t *testing.T) {
	ffmpeg := ffmpegForTest(t)
	a := newArchiveStore(t.TempDir())
	start := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	w := a.writer(start, nil)
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100", "-t", "72", "-ac", "2", "-c:a", "libmp3lame", "-b:a", "128k", "-reservoir", "0", "-write_xing", "0", "-id3v2_version", "0", "-f", "mp3", "pipe:1")
	cmd.Stdout = w
	cmd.Stderr = os.Stderr
	if e := cmd.Run(); e != nil {
		t.Fatal(e)
	}
	defer w.Close()
	from, to := start.Add(55*time.Second), start.Add(65*time.Second)
	segs, e := a.segments(from, to)
	if e != nil || len(segs) != 2 || segs[1].data == nil {
		t.Fatalf("segments: %d, %v", len(segs), e)
	}
	desktop := t.TempDir()
	out, e := a.export(context.Background(), ffmpeg, desktop, from, to)
	if e != nil {
		t.Fatal(e)
	}
	clips, _, _ := archiveClips(segs, from, to)
	var original bytes.Buffer
	if e := feedArchiveClips(context.Background(), &original, clips); e != nil {
		t.Fatal(e)
	}
	frames, e := exec.Command(ffmpeg, "-v", "error", "-i", out.Path,
		"-c:a", "copy", "-write_xing", "0", "-id3v2_version", "0", "-f", "mp3", "pipe:1").Output()
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(frames, original.Bytes()) {
		t.Fatalf("export changed the selected MP3 frames: got %d bytes, want %d", len(frames), original.Len())
	}
	probe, e := exec.LookPath("ffprobe")
	if e != nil {
		t.Skip("FFprobe unavailable")
	}
	b, e := exec.Command(probe, "-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", out.Path).Output()
	if e != nil {
		t.Fatal(e)
	}
	d, e := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	if e != nil || d < 9.9 || d > 10.1 {
		t.Fatalf("expected 10s MP3, got %s", b)
	}
	// A missing suffix is allowed, but disclosed and labelled partial.
	partial, e := a.export(context.Background(), ffmpeg, desktop, from, start.Add(80*time.Second))
	if e != nil || partial.Missing < 7*time.Second || !strings.Contains(partial.Path, "_parcial") {
		t.Fatalf("missing audio not disclosed: %+v, %v", partial, e)
	}
	if _, e = a.export(context.Background(), ffmpeg, desktop, start.Add(90*time.Second), start.Add(100*time.Second)); e == nil {
		t.Fatal("empty interval produced an export")
	}
	files, _ := os.ReadDir(desktop)
	if len(files) != 2 {
		t.Fatal("unexpected output count")
	}

	if e = w.Close(); e != nil {
		t.Fatal(e)
	}
	segs, e = a.segments(from, to)
	if e != nil || len(segs) != 2 || segs[1].data != nil {
		t.Fatal("final partial segment not persisted")
	}
}
func TestArchiveRetentionAndRestore(t *testing.T) {
	previous := t.TempDir()
	a := newArchiveStore(t.TempDir(), previous)
	now := time.Now().UTC()
	for _, at := range []time.Time{now.Add(-31 * 24 * time.Hour), now.Add(-29 * 24 * time.Hour)} {
		dir := filepath.Join(a.root, at.Format("2006-01-02"))
		if e := os.MkdirAll(dir, 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(filepath.Join(dir, archiveFilename(at, 100)), []byte("recorded"), 0600); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("unrelated"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	old := now.Add(-31 * 24 * time.Hour)
	previousDay := filepath.Join(previous, old.Format("2006-01-02"))
	if e := os.MkdirAll(previousDay, 0700); e != nil {
		t.Fatal(e)
	}
	previousFile := filepath.Join(previousDay, archiveFilename(old, 100))
	if e := os.WriteFile(previousFile, []byte("previous recording"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := a.prune(now); e != nil {
		t.Fatal(e)
	}
	if data, e := os.ReadFile(previousFile); e != nil || string(data) != "previous recording" {
		t.Fatalf("retention modified the previous folder: %q, %v", data, e)
	}
	if _, e := os.Stat(filepath.Join(a.root, old.Format("2006-01-02"), archiveFilename(old, 100))); !os.IsNotExist(e) {
		t.Fatal("old segment retained")
	}
	if _, e := os.Stat(filepath.Join(a.root, old.Format("2006-01-02"), "keep.txt")); e != nil {
		t.Fatal("unrelated file deleted")
	}
	recent := now.Add(-29 * 24 * time.Hour)
	if _, e := os.Stat(filepath.Join(a.root, recent.Format("2006-01-02"), archiveFilename(recent, 100))); e != nil {
		t.Fatal("recent recording deleted")
	}
	// An interrupted archive consists of complete MPEG frames and a partial tail.
	dir := filepath.Join(a.root, now.Format("2006-01-02"))
	os.MkdirAll(dir, 0700)
	part := filepath.Join(dir, strings.Split(archiveFilename(now, 1), "-")[0]+".part")
	frame := make([]byte, 417)
	copy(frame, []byte{0xff, 0xfb, 0x90, 0x64})
	body := append(append([]byte(nil), frame...), frame[:100]...)
	if e := os.WriteFile(part, body, 0600); e != nil {
		t.Fatal(e)
	}
	a.restore()
	info, e := os.Stat(filepath.Join(dir, archiveFilename(now, 1)))
	if e != nil || info.Size() != 417 {
		t.Fatalf("restore failed: %v", e)
	}
	if frameDuration(10000000) < 24*time.Hour {
		t.Fatal("duration overflow")
	}
}
func TestArchiveContinuesWhenIcecastUnavailableAndStopped(t *testing.T) {
	ffmpeg := ffmpegForTest(t)
	c := newController(ffmpeg, "icecast://source:unused@127.0.0.1:1/test", "")
	c.state.PreferredDevice = "test:tone"
	c.state.AutoConfigured = true
	r := newRadioEngine(c, t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	r.start(ctx)
	defer func() { cancel(); r.wait() }()
	waitUntil(t, 8*time.Second, func() bool { return c.status().Recording && c.status().Capturing })
	if !c.status().Running {
		t.Fatal("automatic stream was not requested")
	}
	r.stopStream()
	if c.status().Running {
		t.Fatal("transmission not stopped")
	}
	first := time.Now()
	time.Sleep(1800 * time.Millisecond)
	if s := c.status(); !s.Recording || !s.Capturing || s.Running || s.Connected {
		t.Fatalf("unexpected state: %+v", s)
	}
	segs, e := r.store.segments(first.Add(-time.Second), time.Now())
	if e != nil || len(segs) == 0 || !segs[len(segs)-1].end().After(first.Add(500*time.Millisecond)) {
		t.Fatalf("archive not advancing while off air: %v", e)
	}
}

// Independent encoder sessions, as in an application update or outage.
// The output must contain both sides and no silence for the missing interval.
func TestArchiveExportAcrossRestartGap(t *testing.T) {
	ffmpeg := ffmpegForTest(t)
	probe, e := exec.LookPath("ffprobe")
	if e != nil {
		t.Skip("FFprobe unavailable")
	}
	old := newArchiveStore(t.TempDir())
	a := newArchiveStore(t.TempDir(), old.root)
	start := time.Now().Add(-time.Hour).Truncate(time.Second)
	for i, at := range []time.Time{start, start.Add(8 * time.Second)} {
		store := a
		if i == 0 {
			store = old
		}
		w := store.writer(at, nil)
		cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency="+strconv.Itoa(440+i*440)+":sample_rate=44100", "-t", "4", "-ac", "2", "-c:a", "libmp3lame", "-b:a", "128k", "-reservoir", "0", "-write_xing", "0", "-id3v2_version", "0", "-f", "mp3", "pipe:1")
		cmd.Stdout = w
		cmd.Stderr = os.Stderr
		if e := cmd.Run(); e != nil {
			t.Fatal(e)
		}
		if e := w.Close(); e != nil {
			t.Fatal(e)
		}
	}
	for _, tc := range []struct{ from, to, audio, missing time.Duration }{
		{time.Second, 11 * time.Second, 6 * time.Second, 4 * time.Second},
		{-2 * time.Second, 14 * time.Second, 8 * time.Second, 8 * time.Second},
	} {
		out, e := a.export(context.Background(), ffmpeg, t.TempDir(), start.Add(tc.from), start.Add(tc.to))
		if e != nil {
			t.Fatal(e)
		}
		if out.Requested != tc.to-tc.from || absGap(out.Available-tc.audio) > 150*time.Millisecond || absGap(out.Missing-tc.missing) > 150*time.Millisecond || !strings.Contains(out.Path, "_parcial") {
			t.Fatalf("incorrect partial export: %+v", out)
		}
		b, e := exec.Command(probe, "-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", out.Path).Output()
		if e != nil {
			t.Fatal(e)
		}
		d, e := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
		if e != nil || absGap(time.Duration(d*float64(time.Second))-tc.audio) > 150*time.Millisecond {
			t.Fatalf("expected %s MP3, got %s", tc.audio, b)
		}
	}
	missingActive := newArchiveStore(filepath.Join(t.TempDir(), "ausente"), old.root)
	if out, err := missingActive.export(context.Background(), ffmpeg, t.TempDir(), start, start.Add(4*time.Second)); err != nil || out.Available < 3*time.Second {
		t.Fatalf("previous archive unavailable with an offline active folder: %+v, %v", out, err)
	}
	destination := archiveOutput{path: filepath.Join(t.TempDir(), "Meu programa.mp3")}
	named, err := a.exportTo(context.Background(), ffmpeg, "", start, start.Add(12*time.Second), &destination)
	if err != nil || named.Path != destination.path || named.Missing < 3*time.Second {
		t.Fatalf("named partial export: %+v, %v", named, err)
	}
}
func absGap(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func TestArchiveOverlapDoesNotDuplicate(t *testing.T) {
	start := time.Now()
	frameCount := int64(150)
	end := start.Add(frameDuration(frameCount * 3))
	segs := []archiveSegment{
		{start: start, frames: frameCount * 2},
		{start: start.Add(frameDuration(frameCount)), frames: frameCount * 2},
	}
	clips, available, missing := archiveClips(segs, start, end)
	if len(clips) != 2 || missing > time.Millisecond || absGap(available-end.Sub(start)) > 30*time.Millisecond || clips[1].first < frameCount {
		t.Fatalf("overlap duplicated: %+v available=%s missing=%s", clips, available, missing)
	}
}
