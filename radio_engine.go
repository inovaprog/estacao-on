package main

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"time"
)

// Windows uses one capture process, with independent bounded output queues.
// A slow or disconnected Icecast connection must never stall recording.
type radioEngine struct {
	c             *Controller
	store         *archiveStore
	ctx           context.Context
	done          chan struct{}
	mu            sync.Mutex
	captureCancel context.CancelFunc
	streamEpoch   uint64
	exports       sync.WaitGroup
}

func newRadioEngine(c *Controller, root string, previous ...string) *radioEngine {
	return &radioEngine{c: c, store: newArchiveStore(root, previous...), done: make(chan struct{})}
}
func (r *radioEngine) update(f func(*Status)) { r.c.mu.Lock(); f(&r.c.state); r.c.mu.Unlock() }

func (r *radioEngine) start(ctx context.Context) {
	r.ctx = ctx
	autoTransmit := r.c.autoTransmit()
	r.update(func(s *Status) {
		s.Running = autoTransmit && s.AutoConfigured && s.FFmpegFound && s.PreferredDevice != ""
		if s.Running {
			s.Mode = "stream"
			s.Message = "Conectando ao Icecast..."
		}
		s.RecordMessage = "Preparando gravação..."
	})
	go r.run()
}
func (r *radioEngine) wait() { <-r.done; r.exports.Wait() }

func (r *radioEngine) startStream(id string) error {
	s := r.c.status()
	if !s.AutoConfigured || !s.FFmpegFound || !strings.HasPrefix(id, "dshow:audio=") {
		return errors.New("Confira a fonte de áudio, FFmpeg e station.json.")
	}
	if err := r.c.selectDevice(id); err != nil {
		return err
	}
	if s.PreferredDevice != id {
		r.sourceChanged()
	}
	r.mu.Lock()
	r.streamEpoch++
	r.update(func(s *Status) {
		s.Running = true
		s.Mode = "stream"
		s.Connected = false
		s.Message = "Conectando ao Icecast..."
	})
	r.mu.Unlock()
	return nil
}
func (r *radioEngine) stopStream() {
	r.mu.Lock()
	r.streamEpoch++
	r.update(func(s *Status) {
		s.Running = false
		s.Mode = "idle"
		s.Connected = false
		s.Message = "Transmissão parada."
	})
	r.mu.Unlock()
}
func (r *radioEngine) sourceChanged() {
	r.mu.Lock()
	if r.captureCancel != nil {
		r.captureCancel()
	}
	r.mu.Unlock()
}
func (r *radioEngine) streamState() (bool, uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.c.status().Running, r.streamEpoch
}
func (r *radioEngine) streamProgress(epoch uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if epoch != r.streamEpoch {
		return
	}
	r.update(func(s *Status) {
		if s.Running {
			s.Connected = true
			s.Message = "Transmitindo para o Icecast"
		}
	})
}
func (r *radioEngine) streamOffline(message string) {
	r.update(func(s *Status) {
		s.Connected = false
		if s.Running {
			s.Message = message
		}
	})
}

type pcmSink struct {
	q      chan []byte
	done   chan struct{}
	cancel context.CancelFunc
	once   sync.Once
}

func (s *pcmSink) close(graceful bool) {
	s.once.Do(func() {
		close(s.q)
		if !graceful {
			s.cancel()
		}
	})
}
func (s *pcmSink) stopped() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}
func (s *pcmSink) push(b []byte) bool {
	if s.stopped() {
		return false
	}
	select {
	case s.q <- b:
		return true
	default:
		return false
	}
}
func (s *pcmSink) drain(graceful bool) {
	s.close(graceful)
	go func() {
		select {
		case <-s.done:
		case <-time.After(5 * time.Second):
			s.cancel()
		}
	}()
}
func (s *pcmSink) finish(graceful bool) {
	s.close(graceful)
	select {
	case <-s.done:
	case <-time.After(5 * time.Second):
		s.cancel()
		<-s.done
	}
}

// A sink owns its FFmpeg, even if it exits before consuming its input. Waiting
// for it and writing PCM are independent, so a failed process can't deadlock.
func openPCMSink(ffmpeg string, args []string, output io.Writer, capacity int, finish func(error)) (*pcmSink, error) {
	ctx, cancel := context.WithCancel(context.Background())
	cmd := hiddenCommand(ctx, ffmpeg, args...)
	cmd.Stdout = output
	var stderr tailBuffer
	cmd.Stderr = &stderr
	pipe, e := cmd.StdinPipe()
	if e != nil {
		cancel()
		return nil, e
	}
	if e = cmd.Start(); e != nil {
		pipe.Close()
		cancel()
		return nil, e
	}
	s := &pcmSink{q: make(chan []byte, capacity), done: make(chan struct{}), cancel: cancel}
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		defer pipe.Close()
		for {
			select {
			case <-ctx.Done():
				return
			case b, ok := <-s.q:
				if !ok {
					return
				}
				if _, e := pipe.Write(b); e != nil {
					return
				}
			}
		}
	}()
	go func() {
		e := cmd.Wait()
		cancel()
		<-writerDone
		if finish != nil {
			finish(e)
		}
		close(s.done)
	}()
	return s, nil
}

func (r *radioEngine) openArchive(at time.Time) (*pcmSink, error) {
	if e := r.store.prepare(); e != nil {
		return nil, e
	}
	w := r.store.writer(at, func() {
		r.update(func(s *Status) { s.Recording = true; s.RecordMessage = "Gravando • últimos 30 dias" })
	})
	s, e := openPCMSink(r.c.ffmpeg, archiveEncoderArgs(), w, 200, func(err error) {
		if e := w.Close(); err == nil {
			err = e
		}
		r.update(func(s *Status) {
			s.Recording = false
			if err != nil {
				s.RecordMessage = "Falha na gravação. Confira o disco."
			} else {
				s.RecordMessage = "Aguardando gravação..."
			}
		})
	})
	return s, e
}

func (r *radioEngine) run() {
	defer close(r.done)
	r.store.restore()
	// Cleanup also runs during capture. It never touches exported files.
	cleanupCtx, cleanupCancel := context.WithCancel(r.ctx)
	defer cleanupCancel()
	go func() {
		tick := time.NewTicker(time.Hour)
		defer tick.Stop()
		for {
			_ = r.store.prune(time.Now())
			select {
			case <-cleanupCtx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	for r.ctx.Err() == nil {
		s := r.c.status()
		id := s.PreferredDevice
		driver, input, ok := strings.Cut(id, ":")
		if !ok || input == "" || (driver != "dshow" && driver != "test") || r.c.ffmpeg == "" {
			r.update(func(s *Status) {
				s.RecordMessage = "Aguardando fonte de áudio"
				if s.Running {
					s.Message = "Aguardando fonte de áudio..."
				}
			})
		} else {
			ctx, cancel := context.WithCancel(r.ctx)
			r.mu.Lock()
			r.captureCancel = cancel
			r.mu.Unlock()
			r.capture(ctx, cancel, Device{ID: id, Driver: driver, Input: input})
			cancel()
			r.mu.Lock()
			r.captureCancel = nil
			r.mu.Unlock()
			if r.c.status().PreferredDevice != id {
				continue
			}
		}
		select {
		case <-r.ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (r *radioEngine) capture(ctx context.Context, cancel context.CancelFunc, d Device) {
	cmd := hiddenCommand(ctx, r.c.ffmpeg, captureArgs(d)...)
	var stderr tailBuffer
	cmd.Stderr = &stderr
	reader, e := cmd.StdoutPipe()
	if e != nil {
		return
	}
	if e = cmd.Start(); e != nil {
		r.update(func(s *Status) {
			s.RecordMessage = "Não foi possível abrir a entrada"
			if s.Running {
				s.Message = "Aguardando entrada de áudio..."
			}
		})
		return
	}
	// Detect disconnected or frozen capture devices.
	pulse := make(chan struct{}, 1)
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		timer := time.NewTimer(12 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-pulse:
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(12 * time.Second)
			case <-timer.C:
				cancel()
				return
			}
		}
	}()
	var archive, stream, closingArchive, closingStream *pcmSink
	var epoch uint64
	var retryArchive, retryStream time.Time
	var lastAudio time.Time
	var archiveBegin time.Time
	var archiveSamples int64
	defer func() {
		cancel()
		_ = cmd.Wait()
		<-watchDone
		if stream != nil {
			stream.finish(false)
		}
		if archive != nil {
			archive.finish(true)
		}
		if closingArchive != nil {
			closingArchive.finish(true)
		}
		if closingStream != nil {
			closingStream.finish(false)
		}
		r.update(func(s *Status) {
			s.Capturing = false
			s.Recording = false
			s.Connected = false
			s.Input = silentLevel()
			s.Output = silentLevel()
			s.Clipping = false
			if r.ctx.Err() == nil {
				s.RecordMessage = "Aguardando entrada de áudio"
				if s.Running {
					s.Message = "Aguardando entrada de áudio..."
				}
			}
		})
	}()
	buf := make([]byte, sampleRate/20*8)
	for ctx.Err() == nil {
		n, err := io.ReadFull(reader, buf)
		if n >= 8 {
			now := time.Now()
			if closingArchive != nil && closingArchive.stopped() {
				closingArchive = nil
			}
			if closingStream != nil && closingStream.stopped() {
				closingStream = nil
			}
			// If the wall clock has drifted significantly from the sample clock,
			// re-anchor the archive instead of assigning misleading timestamps.
			drift := time.Duration(0)
			if archive != nil {
				drift = now.UTC().Sub(archiveBegin.UTC().Add(time.Duration(archiveSamples/sampleRate)*time.Second + time.Duration(archiveSamples%sampleRate)*time.Second/sampleRate))
			}
			if !lastAudio.IsZero() && (now.Sub(lastAudio) > 2*time.Second || drift > 3*time.Second || drift < -3*time.Second) {
				// A real capture interruption must not be hidden by joining
				// old and new audio into one nominally continuous segment.
				if archive != nil {
					archive.drain(true)
					closingArchive = archive
					archive = nil
				}
			}
			lastAudio = now
			select {
			case pulse <- struct{}{}:
			default:
			}
			b := append([]byte(nil), buf[:n-n%8]...)
			in, out, clip := processPCM(b, r.c.status().Gain)
			r.update(func(s *Status) { s.Capturing = true; s.Input = in; s.Output = out; s.Clipping = clip })
			if archive != nil && archive.stopped() {
				archive.close(false)
				archive = nil
				retryArchive = now.Add(2 * time.Second)
			}
			if archive == nil && closingArchive == nil && !now.Before(retryArchive) {
				archiveBegin = now.Add(-time.Duration(len(b)/8) * time.Second / sampleRate)
				archiveSamples = 0
				archive, e = r.openArchive(archiveBegin)
				if e != nil {
					r.update(func(s *Status) { s.Recording = false; s.RecordMessage = "Falha na gravação. Confira o disco." })
					retryArchive = now.Add(5 * time.Second)
				}
			}
			if archive != nil && !archive.push(b) {
				// Keep all queued audio, then start a fresh timestamped file.
				archive.drain(true)
				closingArchive = archive
				archive = nil
				retryArchive = now.Add(time.Second)
				r.update(func(s *Status) { s.Recording = false; s.RecordMessage = "Gravação interrompida. Tentando novamente." })
			} else if archive != nil {
				archiveSamples += int64(len(b) / 8)
			}
			wanted, v := r.streamState()
			if stream != nil && (!wanted || v != epoch || stream.stopped()) {
				stream.drain(false)
				closingStream = stream
				stream = nil
				if wanted && v == epoch {
					retryStream = now.Add(10 * time.Second)
					r.streamOffline("Reconectando ao Icecast...")
				}
			}
			if v != epoch {
				retryStream = time.Time{}
				epoch = v
			}
			if wanted && stream == nil && closingStream == nil && !now.Before(retryStream) {
				currentEpoch := epoch
				stream, e = openPCMSink(r.c.ffmpeg, encoderArgs(r.c.batDestination), &progressWriter{onProgress: func() { r.streamProgress(currentEpoch) }}, 40, nil)
				if e != nil {
					retryStream = now.Add(10 * time.Second)
					r.streamOffline("Reconectando ao Icecast...")
				}
			}
			if stream != nil && !stream.push(b) {
				stream.drain(false)
				closingStream = stream
				stream = nil
				retryStream = now.Add(10 * time.Second)
				r.streamOffline("Reconectando ao Icecast...")
			}
		}
		if err != nil {
			return
		}
	}
}
