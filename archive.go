package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const archiveRetention = 30 * 24 * time.Hour
const archiveFrames = 2297 // ~60 seconds at 44.1 kHz, 1152 samples per MP3 frame

func frameDuration(n int64) time.Duration {
	samples := n * 1152
	return time.Duration(samples/sampleRate)*time.Second + time.Duration(samples%sampleRate)*time.Second/sampleRate
}

func archiveRoot() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base, _ = os.UserCacheDir()
	}
	if base == "" {
		return ""
	}
	return filepath.Join(base, "Radio Lideranca", "Gravacoes")
}

func archiveEncoderArgs() []string {
	return []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-f", "f32le", "-ar", "44100", "-ac", "2", "-i", "pipe:0",
		"-c:a", "libmp3lame", "-b:a", "128k", "-reservoir", "0", "-write_xing", "0", "-id3v2_version", "0", "-f", "mp3", "pipe:1"}
}

// The recorder uses a fixed MPEG-1 Layer III format with no tags or bit
// reservoir. Each complete frame can start an independently playable segment.
func mp3FrameSize(b []byte) int {
	if len(b) < 4 || b[0] != 0xff || b[1]&0xfe != 0xfa || b[2]&0xfc != 0x90 {
		return 0
	}
	return 144000*128/44100 + int((b[2]>>1)&1)
}

type archiveSegment struct {
	path   string
	start  time.Time
	frames int64
	data   []byte // snapshot of the currently open segment
}

func (s archiveSegment) end() time.Time { return s.start.Add(frameDuration(s.frames)) }

type archiveStore struct {
	root      string
	mu        sync.Mutex   // atomic rotation and snapshot of the active file
	usage     sync.RWMutex // retention may not delete inputs during export
	active    *archiveWriter
	lastWrite atomic.Int64
	lastSaved atomic.Int64
}

func newArchiveStore(root string) *archiveStore { return &archiveStore{root: root} }

func (a *archiveStore) markSaved(at time.Time) {
	if at.UnixNano() > a.lastSaved.Load() {
		a.lastSaved.Store(at.UnixNano())
	}
}

func (a *archiveStore) prepare() error {
	if a.root == "" {
		return errors.New("Pasta de gravações indisponível")
	}
	return os.MkdirAll(a.root, 0700)
}

func archiveFilename(start time.Time, frames int64) string {
	return fmt.Sprintf("%019d-%06d.mp3", start.UnixNano(), frames)
}

func parseArchiveName(name string) (time.Time, int64, bool) {
	name, ok := strings.CutSuffix(name, ".mp3")
	t, n, ok2 := strings.Cut(name, "-")
	if !ok || !ok2 || len(t) != 19 {
		return time.Time{}, 0, false
	}
	ts, e1 := strconv.ParseInt(t, 10, 64)
	frames, e2 := strconv.ParseInt(n, 10, 64)
	if e1 != nil || e2 != nil || ts <= 0 || frames <= 0 || frames > archiveFrames {
		return time.Time{}, 0, false
	}
	return time.Unix(0, ts).UTC(), frames, true
}

type archiveWriter struct {
	store   *archiveStore
	base    time.Time
	total   int64
	start   time.Time
	frames  int64
	file    *os.File
	pending []byte
	onWrite func()
}

func (a *archiveStore) writer(at time.Time, onWrite func()) *archiveWriter {
	return &archiveWriter{store: a, base: at.UTC(), onWrite: onWrite}
}

func (w *archiveWriter) open() error {
	w.start = w.base.Add(frameDuration(w.total))
	dir := filepath.Join(w.store.root, w.start.Format("2006-01-02"))
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, fmt.Sprintf("%019d.part", w.start.UnixNano())), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	w.file = f
	w.store.active = w
	return nil
}

func (w *archiveWriter) finish() error {
	if w.file == nil {
		return nil
	}
	f := w.file
	w.file = nil
	w.store.active = nil
	err := f.Sync()
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if w.frames == 0 {
		return os.Remove(f.Name())
	}
	err = os.Rename(f.Name(), filepath.Join(filepath.Dir(f.Name()), archiveFilename(w.start, w.frames)))
	if err == nil {
		w.store.markSaved(w.start.Add(frameDuration(w.frames)))
	}
	w.frames = 0
	return err
}

func (w *archiveWriter) Write(p []byte) (int, error) {
	w.store.mu.Lock()
	defer w.store.mu.Unlock()
	previous := w.total
	defer func() {
		if w.total > previous {
			w.store.lastWrite.Store(time.Now().UnixNano())
		}
	}()
	w.pending = append(w.pending, p...)
	for len(w.pending) >= 4 {
		n := mp3FrameSize(w.pending)
		if n == 0 {
			return 0, errors.New("Formato MP3 de gravação inesperado")
		}
		if len(w.pending) < n {
			break
		}
		if w.file == nil {
			if err := w.open(); err != nil {
				return 0, err
			}
		}
		if _, err := w.file.Write(w.pending[:n]); err != nil {
			return 0, err
		}
		w.pending = w.pending[n:]
		w.frames++
		w.total++
		if w.onWrite != nil {
			w.onWrite()
		}
		if w.frames >= archiveFrames {
			if err := w.finish(); err != nil {
				return 0, err
			}
		}
	}
	return len(p), nil
}
func (w *archiveWriter) Close() error {
	w.store.mu.Lock()
	defer w.store.mu.Unlock()
	return w.finish()
}

// Restore all complete frames of an interrupted recording (e.g. power loss).
func (a *archiveStore) restore() {
	if a.prepare() != nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	_ = filepath.WalkDir(a.root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		if at, frames, ok := parseArchiveName(d.Name()); ok {
			a.markSaved(at.Add(frameDuration(frames)))
			return nil
		}
		base, ok := strings.CutSuffix(d.Name(), ".part")
		if !ok || len(base) != 19 {
			return nil
		}
		ts, e := strconv.ParseInt(base, 10, 64)
		if e != nil || ts <= 0 {
			return nil
		}
		b, e := os.ReadFile(path)
		if e != nil {
			return nil
		}
		var n int64
		off := 0
		for n < archiveFrames && len(b)-off >= 4 {
			size := mp3FrameSize(b[off:])
			if size == 0 || len(b)-off < size {
				break
			}
			off += size
			n++
		}
		if n == 0 {
			_ = os.Remove(path)
			return nil
		}
		if os.Truncate(path, int64(off)) == nil {
			start := time.Unix(0, ts)
			if os.Rename(path, filepath.Join(filepath.Dir(path), archiveFilename(start, n))) == nil {
				a.markSaved(start.Add(frameDuration(n)))
			}
		}
		return nil
	})
}

func (a *archiveStore) segments(from, to time.Time) ([]archiveSegment, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []archiveSegment
	// Only scan relevant UTC day directories (including one earlier day for
	// chunks straddling midnight).
	for day := from.UTC().Truncate(24 * time.Hour).Add(-24 * time.Hour); !day.After(to.UTC()); day = day.AddDate(0, 0, 1) {
		dir := filepath.Join(a.root, day.Format("2006-01-02"))
		entries, e := os.ReadDir(dir)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return nil, e
		}
		for _, d := range entries {
			if !d.Type().IsRegular() {
				continue
			}
			at, n, ok := parseArchiveName(d.Name())
			if !ok {
				continue
			}
			s := archiveSegment{path: filepath.Join(dir, d.Name()), start: at, frames: n}
			if s.end().After(from) && s.start.Before(to) {
				out = append(out, s)
			}
		}
	}
	if w := a.active; w != nil && w.file != nil && w.frames > 0 {
		s := archiveSegment{start: w.start, frames: w.frames}
		if s.end().After(from) && s.start.Before(to) {
			b, e := os.ReadFile(w.file.Name())
			if e != nil {
				return nil, e
			}
			s.data = b
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].start.Before(out[j].start) })
	return out, nil
}

func (a *archiveStore) prune(now time.Time) error {
	a.usage.Lock()
	defer a.usage.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.root == "" {
		return errors.New("Pasta de gravações indisponível")
	}
	cutoff := now.Add(-archiveRetention)
	dirs, e := os.ReadDir(a.root)
	if e != nil {
		return e
	}
	var first error
	for _, d := range dirs {
		if !d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			continue
		}
		day, e := time.Parse("2006-01-02", d.Name())
		if e != nil || day.After(cutoff.UTC()) {
			continue
		}
		dir := filepath.Join(a.root, d.Name())
		files, e := os.ReadDir(dir)
		if e != nil {
			if first == nil {
				first = e
			}
			continue
		}
		for _, f := range files {
			if !f.Type().IsRegular() {
				continue
			}
			at, n, ok := parseArchiveName(f.Name())
			if ok && !at.Add(frameDuration(n)).After(cutoff) {
				if e = os.Remove(filepath.Join(dir, f.Name())); e != nil && first == nil {
					first = e
				}
			}
		}
		_ = os.Remove(dir) // only if now empty
	}
	return first
}

func parseArchiveTime(s string, loc *time.Location) (time.Time, error) {
	for _, layout := range []string{"02/01/2006 15:04:05", "02/01/2006 15:04"} {
		if t, e := time.ParseInLocation(layout, strings.TrimSpace(s), loc); e == nil {
			return t, nil
		}
	}
	return time.Time{}, errors.New("Use o formato DD/MM/AAAA HH:MM:SS (ou HH:MM).")
}

// An export is a sequence of non-overlapping, whole MP3 frames within
// the requested wall-clock interval. Missing periods are skipped, never
// padded or mistaken for recorded audio. The original files remain intact.
type archiveClip struct {
	segment     archiveSegment
	first, last int64 // half-open frame indices
}
type archiveExport struct {
	Path                 string
	Requested, Available time.Duration
	Missing              time.Duration
}

func archiveClips(segments []archiveSegment, from, to time.Time) ([]archiveClip, time.Duration, time.Duration) {
	var clips []archiveClip
	var available, covered time.Duration
	cursor := from
	for _, s := range segments {
		start, end := s.start, s.end()
		if start.Before(cursor) {
			start = cursor
		}
		if end.After(to) {
			end = to
		}
		if !end.After(start) {
			continue
		}
		// Trim using the actual frame timestamps, including overlapping
		// encoder sessions (e.g. after a clock correction or restart).
		first := int64(sort.Search(int(s.frames), func(i int) bool { return !s.start.Add(frameDuration(int64(i))).Before(start) }))
		last := int64(sort.Search(int(s.frames)+1, func(i int) bool { return s.start.Add(frameDuration(int64(i))).After(end) })) - 1
		if last > s.frames {
			last = s.frames
		}
		if last > first {
			clips = append(clips, archiveClip{s, first, last})
			available += frameDuration(last - first)
			covered += end.Sub(start)
			cursor = end
		}
	}
	missing := to.Sub(from) - covered
	if missing < 0 {
		missing = 0
	}
	return clips, available, missing
}

// Copy 1 segment at a time, validating its frames. Only selected frames are
// forwarded to FFmpeg. Memory stays below roughly one minute of MP3.
func feedArchiveClips(ctx context.Context, w io.Writer, clips []archiveClip) error {
	for _, c := range clips {
		if e := ctx.Err(); e != nil {
			return e
		}
		b := c.segment.data
		if b == nil {
			var e error
			b, e = os.ReadFile(c.segment.path)
			if e != nil {
				return e
			}
		}
		off, begin, end := 0, -1, -1
		for i := int64(0); i <= c.segment.frames; i++ {
			if i == c.first {
				begin = off
			}
			if i == c.last {
				end = off
			}
			if i == c.segment.frames {
				break
			}
			size := mp3FrameSize(b[off:])
			if size == 0 || off+size > len(b) {
				return errors.New("Uma gravação está danificada ou incompleta.")
			}
			off += size
		}
		if off != len(b) || begin < 0 || end <= begin {
			return errors.New("Uma gravação está danificada ou incompleta.")
		}
		if _, e := io.Copy(w, bytes.NewReader(b[begin:end])); e != nil {
			return e
		}
	}
	return nil
}

func (a *archiveStore) export(ctx context.Context, ffmpeg, desktop string, from, to time.Time) (archiveExport, error) {
	if !to.After(from) {
		return archiveExport{}, errors.New("O horário final deve ser posterior ao inicial.")
	}
	now := time.Now()
	if from.Before(now.Add(-archiveRetention)) || to.After(now) {
		return archiveExport{}, errors.New("Escolha um intervalo dentro dos últimos 30 dias, até agora.")
	}
	if ffmpeg == "" {
		return archiveExport{}, errors.New("FFmpeg não encontrado.")
	}
	if e := a.prepare(); e != nil {
		return archiveExport{}, e
	}
	a.usage.RLock()
	defer a.usage.RUnlock()
	segments, e := a.segments(from, to)
	if e != nil {
		return archiveExport{}, e
	}
	clips, available, missing := archiveClips(segments, from, to)
	if len(clips) == 0 || available <= 0 {
		return archiveExport{}, errors.New("Nenhuma gravação disponível nesse intervalo.")
	}
	temp, e := os.CreateTemp(desktop, "Estacao-*.tmp")
	if e != nil {
		return archiveExport{}, e
	}
	tmp := temp.Name()
	temp.Close()
	defer os.Remove(tmp)
	var stderr tailBuffer
	// The recorder produces independent MP3 frames. Copy them unchanged and
	// let the MP3 muxer write the duration and seek metadata for the new file.
	cmd := hiddenCommand(ctx, ffmpeg, "-hide_banner", "-nostdin", "-loglevel", "error", "-xerror", "-y", "-f", "mp3", "-i", "pipe:0", "-c:a", "copy", "-f", "mp3", tmp)
	cmd.Stderr = &stderr
	pipe, e := cmd.StdinPipe()
	if e != nil {
		return archiveExport{}, e
	}
	if e = cmd.Start(); e != nil {
		pipe.Close()
		return archiveExport{}, e
	}
	feedErr := feedArchiveClips(ctx, pipe, clips)
	pipe.Close()
	if e = cmd.Wait(); e != nil {
		return archiveExport{}, fmt.Errorf("Não foi possível gerar o MP3: %s", stderr.summary(""))
	}
	if feedErr != nil {
		return archiveExport{}, feedErr
	}
	info, e := os.Stat(tmp)
	expected := int64(available.Seconds() * 16000)
	if e != nil || info.Size() <= 0 || info.Size() < expected-2000 || info.Size() > expected+3000 {
		return archiveExport{}, errors.New("O MP3 não foi gerado corretamente.")
	}
	if ctx.Err() != nil {
		return archiveExport{}, ctx.Err()
	}
	name := fmt.Sprintf("Estacao_%s_a_%s", from.Local().Format("2006-01-02_15-04-05"), to.Local().Format("2006-01-02_15-04-05"))
	if missing > 60*time.Millisecond {
		name += "_parcial"
	}
	for i := 0; ; i++ {
		suffix := ""
		if i > 0 {
			suffix = fmt.Sprintf("_%d", i+1)
		}
		path := filepath.Join(desktop, name+suffix+".mp3")
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			if e = os.Rename(tmp, path); e != nil {
				return archiveExport{}, e
			}
			return archiveExport{Path: path, Requested: to.Sub(from), Available: available, Missing: missing}, nil
		} else if err != nil {
			return archiveExport{}, err
		}
	}
}

func formatArchiveDuration(d time.Duration) string {
	n := int64(d.Round(time.Second) / time.Second)
	if n < 0 {
		n = 0
	}
	if n >= 3600 {
		return fmt.Sprintf("%dh %02dmin %02ds", n/3600, n%3600/60, n%60)
	}
	if n >= 60 {
		return fmt.Sprintf("%dmin %02ds", n/60, n%60)
	}
	return fmt.Sprintf("%ds", n)
}
