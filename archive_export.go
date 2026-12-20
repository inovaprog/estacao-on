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
	"strings"
	"time"
	"unicode/utf16"
)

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
	return a.exportTo(ctx, ffmpeg, desktop, from, to, nil)
}

func (a *archiveStore) exportTo(ctx context.Context, ffmpeg, desktop string, from, to time.Time, selected *archiveOutput) (archiveExport, error) {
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
	if a.root == "" && len(a.previous) == 0 {
		return archiveExport{}, errors.New("Pasta de gravações indisponível.")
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
	if selected != nil {
		desktop = filepath.Dir(selected.path)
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
	result := archiveExport{Requested: to.Sub(from), Available: available, Missing: missing}
	if selected != nil {
		if err := selected.publish(tmp); err != nil {
			return archiveExport{}, err
		}
		result.Path = selected.path
		return result, nil
	}
	name := archiveBaseName(from, to)
	if missing > 60*time.Millisecond {
		name += "_parcial"
	}
	for i := 0; ; i++ {
		suffix := ""
		if i > 0 {
			suffix = fmt.Sprintf("_%d", i+1)
		}
		output := archiveOutput{path: filepath.Join(desktop, name+suffix+".mp3")}
		if err := output.publish(tmp); err == nil {
			result.Path = output.path
			return result, nil
		} else if !errors.Is(err, os.ErrExist) {
			return archiveExport{}, err
		}
	}
}

func archiveBaseName(from, to time.Time) string {
	const layout = "2006-01-02_15-04-05"
	return "Estacao_" + from.Local().Format(layout) + "_a_" + to.Local().Format(layout)
}

func windowsMP3Name(name string) (string, error) {
	for _, r := range name {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return "", errors.New("O nome contém um caractere que o Windows não permite.")
		}
	}
	if name == "" || strings.HasSuffix(name, ".") || strings.TrimSpace(name) != name {
		return "", errors.New("Informe um nome de arquivo válido.")
	}
	base, _, _ := strings.Cut(strings.ToUpper(name), ".")
	base = strings.TrimRight(base, " ")
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9", "COM¹", "COM²", "COM³", "LPT¹", "LPT²", "LPT³":
		return "", errors.New("Esse nome é reservado pelo Windows.")
	}
	if !strings.EqualFold(filepath.Ext(name), ".mp3") {
		name += ".mp3"
	}
	if len(utf16.Encode([]rune(name))) > 255 {
		return "", errors.New("O nome do MP3 é longo demais.")
	}
	return name, nil
}

type archiveOutput struct {
	path      string
	confirmed os.FileInfo
}

func (o archiveOutput) publish(tmp string) error {
	if o.confirmed != nil {
		current, err := os.Lstat(o.path)
		if err != nil || !os.SameFile(current, o.confirmed) || current.Size() != o.confirmed.Size() || !current.ModTime().Equal(o.confirmed.ModTime()) {
			return errors.New("O arquivo de destino mudou. Confirme novamente antes de substituir.")
		}
		return os.Rename(tmp, o.path)
	}
	// Reserve the name without replacing a file created after the dialog closed.
	reserved, err := os.OpenFile(o.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if err = reserved.Close(); err == nil {
		err = os.Rename(tmp, o.path)
	}
	if err != nil {
		_ = os.Remove(o.path)
	}
	return err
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
