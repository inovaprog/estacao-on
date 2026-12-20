package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed web/*
var assets embed.FS

const sampleRate = 44100
const floorDB = -60.0

type Device struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Driver string `json:"driver"`
	Input  string `json:"input"`
}

type Level struct {
	Left      float64 `json:"left"`
	Right     float64 `json:"right"`
	PeakLeft  float64 `json:"peakLeft"`
	PeakRight float64 `json:"peakRight"`
}

func silentLevel() Level { return Level{floorDB, floorDB, floorDB, floorDB} }

type Status struct {
	Capturing             bool    `json:"capturing"`
	Recording             bool    `json:"recording"`
	RecordMessage         string  `json:"recordMessage"`
	Running               bool    `json:"running"`
	Mode                  string  `json:"mode"`
	Message               string  `json:"message"`
	Gain                  float64 `json:"gain"`
	Input                 Level   `json:"input"`
	Output                Level   `json:"output"`
	Clipping              bool    `json:"clipping"`
	Connected             bool    `json:"connected"`
	FFmpegFound           bool    `json:"ffmpegFound"`
	DestinationConfigured bool    `json:"destinationConfigured"`
	PreferredDevice       string  `json:"preferredDevice"`
	AutoStart             bool    `json:"autoStart"`
	AutoSupported         bool    `json:"autoSupported"`
	AutoConfigured        bool    `json:"autoConfigured"`
	AutoActive            bool    `json:"autoActive"`
}

type Controller struct {
	mu             sync.Mutex
	state          Status
	radio          *radioEngine
	ffmpeg         string
	destination    string
	device         string
	devices        []Device
	session        *Session
	prefMu         sync.Mutex
	prefs          Preferences
	prefPath       string
	batDestination string
	autoCancel     context.CancelFunc
	stationCfg     *StationConfig
	stationPath    string
}

type Session struct {
	cancel context.CancelFunc
	done   chan struct{}
}

func newController(ffmpeg, destination, device string) *Controller {
	return &Controller{ffmpeg: ffmpeg, destination: destination, batDestination: destination, device: device, state: Status{
		Mode: "idle", Message: "Pronto para transmitir", Input: silentLevel(), Output: silentLevel(),
		FFmpegFound: ffmpeg != "", DestinationConfigured: destination != "",
	}}
}

func (c *Controller) status() Status          { c.mu.Lock(); defer c.mu.Unlock(); return c.state }
func (c *Controller) setGain(g float64) error { return c.saveGain(g) }

func db(v float64) float64 {
	if v <= 0 {
		return floorDB
	}
	return math.Max(floorDB, math.Min(0, 20*math.Log10(v)))
}

// PCM float32 stereo: measure the original audio, apply gain, saturate at the output.
func processPCM(b []byte, gainDB float64) (Level, Level, bool) {
	gain := math.Pow(10, gainDB/20)
	var sumIn, sumOut, peakIn, peakOut [2]float64
	clip := false
	n := len(b) / 8
	if n == 0 {
		return silentLevel(), silentLevel(), false
	}
	for i := 0; i < n*8; i += 4 {
		ch := (i / 4) % 2
		x := float64(math.Float32frombits(binary.LittleEndian.Uint32(b[i : i+4])))
		if math.IsNaN(x) || math.IsInf(x, 0) {
			x = 0
		}
		a := math.Abs(x)
		sumIn[ch] += x * x
		peakIn[ch] = math.Max(peakIn[ch], a)
		y := x * gain
		if y > 1 {
			y = 1
			clip = true
		} else if y < -1 {
			y = -1
			clip = true
		}
		peakOut[ch] = math.Max(peakOut[ch], math.Abs(y))
		sumOut[ch] += y * y
		binary.LittleEndian.PutUint32(b[i:i+4], math.Float32bits(float32(y)))
	}
	return Level{db(math.Sqrt(sumIn[0] / float64(n))), db(math.Sqrt(sumIn[1] / float64(n))), db(peakIn[0]), db(peakIn[1])},
		Level{db(math.Sqrt(sumOut[0] / float64(n))), db(math.Sqrt(sumOut[1] / float64(n))), db(peakOut[0]), db(peakOut[1])}, clip
}

func captureArgs(d Device) []string {
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "warning"}
	if d.Driver == "test" {
		args = append(args, "-re", "-f", "lavfi", "-i", "aevalsrc=0.25*sin(2*PI*440*t)*(0.12+0.88*abs(sin(2*PI*0.4*t)))|0.22*sin(2*PI*550*t)*(0.12+0.88*abs(sin(2*PI*0.55*t))):s=44100")
	} else {
		args = append(args, "-thread_queue_size", "512")
		if d.Driver == "dshow" {
			args = append(args, "-audio_buffer_size", "100")
		}
		args = append(args, "-f", d.Driver, "-i", d.Input)
	}
	return append(args, "-vn", "-ac", "2", "-ar", "44100", "-c:a", "pcm_f32le", "-f", "f32le", "pipe:1")
}
func encoderArgs(destination string) []string {
	return []string{"-hide_banner", "-nostdin", "-loglevel", "warning", "-nostats", "-stats_period", "0.5", "-progress", "pipe:1", "-f", "f32le", "-ar", "44100", "-ac", "2", "-i", "pipe:0",
		"-c:a", "libmp3lame", "-b:a", "128k", "-write_xing", "0", "-id3v2_version", "0", "-content_type", "audio/mpeg", "-f", "mp3", destination}
}

func validDestination(s string) bool {
	u, e := url.Parse(s)
	return e == nil && u.Scheme == "icecast" && u.Host != "" && u.Path != "" && u.Path != "/"
}

func (c *Controller) start(id, mode, destination string) error {
	c.mu.Lock()
	if c.state.AutoActive {
		c.mu.Unlock()
		return errors.New("Cancele a sessão automática antes de iniciar manualmente")
	}
	e := c.startLocked(id, mode, destination)
	c.mu.Unlock()
	if e == nil {
		_ = c.selectDevice(id)
	}
	return e
}
func (c *Controller) startLocked(id, mode, destination string) error {
	if c.session != nil {
		return errors.New("Pare a sessão atual antes de iniciar outra")
	}
	if c.ffmpeg == "" {
		return errors.New("FFmpeg não encontrado. Verifique a instalação.")
	}
	var found *Device
	for _, d := range c.devices {
		if d.ID == id {
			v := d
			found = &v
			break
		}
	}
	if found == nil {
		return errors.New("Selecione uma fonte de entrada")
	}
	if mode != "monitor" && mode != "stream" {
		return errors.New("Modo inválido")
	}
	if mode == "stream" && found.Driver == "test" {
		return errors.New("A fonte de teste só pode ser usada para monitoramento")
	}
	if strings.TrimSpace(destination) != "" {
		destination = strings.TrimSpace(destination)
		if !validDestination(destination) {
			return errors.New("Informe uma URL Icecast válida")
		}
		c.destination = destination
		c.state.DestinationConfigured = true
	}
	if mode == "stream" && !validDestination(c.destination) {
		return errors.New("Configure o destino Icecast antes de transmitir")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Session{cancel: cancel, done: make(chan struct{})}
	c.session = s
	c.state.Running = true
	c.state.Mode = mode
	c.state.Message = "Iniciando captura..."
	c.state.Connected = false
	c.state.Input = silentLevel()
	c.state.Output = silentLevel()
	c.state.Clipping = false
	go c.run(ctx, s, *found, mode, c.ffmpeg, c.destination)
	return nil
}

func (c *Controller) stop() {
	c.mu.Lock()
	s := c.session
	if c.autoCancel != nil {
		c.autoCancel()
		c.autoCancel = nil
		c.state.AutoActive = false
		if s == nil {
			c.state.Message = "Inicialização automática cancelada"
		}
	}
	if s != nil {
		c.state.Message = "Parando..."
		s.cancel()
	}
	c.mu.Unlock()
}

func (c *Controller) finish(s *Session, message string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session != s {
		return
	}
	c.session = nil
	c.state.Running = false
	c.state.Mode = "idle"
	c.state.Connected = false
	c.state.Message = message
	c.state.Input = silentLevel()
	c.state.Output = silentLevel()
	c.state.Clipping = false
	close(s.done)
}

// Limit stderr in memory and redact the whole destination before showing errors.
type tailBuffer struct {
	mu sync.Mutex
	b  []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > 4096 {
		t.b = append([]byte(nil), t.b[len(t.b)-4096:]...)
	}
	return len(p), nil
}

var urlPattern = regexp.MustCompile(`(?i)(?:icecast|https?)://[^\s"'<>]+`)

func (t *tailBuffer) summary(destination string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := string(t.b)
	if destination != "" {
		s = strings.ReplaceAll(s, destination, "[destino]")
	}
	s = urlPattern.ReplaceAllString(s, "[destino]")
	if u, e := url.Parse(destination); e == nil && u.User != nil {
		if pass, ok := u.User.Password(); ok && pass != "" {
			s = strings.ReplaceAll(s, pass, "[oculto]")
			s = strings.ReplaceAll(s, url.PathEscape(pass), "[oculto]")
		}
	}
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			if len(l) > 240 {
				l = l[:240]
			}
			return l
		}
	}
	return ""
}

// FFmpeg reports progress only after muxing audio packets. Do not mark the
// stream active just because its input pipe accepted PCM.
type progressWriter struct {
	pending    string
	onProgress func()
}

func (p *progressWriter) Write(b []byte) (int, error) {
	p.pending += string(b)
	for {
		i := strings.IndexByte(p.pending, '\n')
		if i < 0 {
			break
		}
		line := strings.TrimSpace(p.pending[:i])
		p.pending = p.pending[i+1:]
		if v, ok := strings.CutPrefix(line, "out_time_us="); ok {
			if n, e := strconv.ParseInt(v, 10, 64); e == nil && n > 0 {
				p.onProgress()
			}
		}
	}
	if len(p.pending) > 4096 {
		p.pending = ""
	}
	return len(b), nil
}

func (c *Controller) run(ctx context.Context, s *Session, d Device, mode, ffmpeg, destination string) {
	message := "Sessão encerrada"
	defer func() { s.cancel(); c.finish(s, message) }()
	workCtx, workCancel := context.WithCancel(ctx)
	defer workCancel()
	capCmd := hiddenCommand(workCtx, ffmpeg, captureArgs(d)...)
	var capErr, encErr tailBuffer
	capCmd.Stderr = &capErr
	reader, e := capCmd.StdoutPipe()
	if e != nil {
		message = "Não foi possível abrir a captura"
		return
	}
	var enc *exec.Cmd
	var writer io.WriteCloser
	var encDone chan error
	if mode == "stream" {
		enc = hiddenCommand(workCtx, ffmpeg, encoderArgs(destination)...)
		enc.Stderr = &encErr
		enc.Stdout = &progressWriter{onProgress: func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.session == s && ctx.Err() == nil {
				c.state.Connected = true
				c.state.Message = "Transmitindo para o Icecast"
			}
		}}
		writer, e = enc.StdinPipe()
		if e != nil {
			message = "Não foi possível preparar a transmissão"
			return
		}
		if e = enc.Start(); e != nil {
			writer.Close()
			message = "Não foi possível iniciar o FFmpeg de transmissão"
			return
		}
		encDone = make(chan error, 1)
		go func() { encDone <- enc.Wait(); workCancel() }()
	}
	if e = capCmd.Start(); e != nil {
		if writer != nil {
			writer.Close()
		}
		workCancel()
		if encDone != nil {
			<-encDone
		}
		message = "Não foi possível iniciar o FFmpeg de captura"
		return
	}
	// If no samples arrive, the session is not healthy. Bound device/connection hangs.
	progress := make(chan struct{}, 1)
	watchDone := make(chan struct{})
	timedOut := make(chan struct{}, 1)
	go func() {
		timer := time.NewTimer(12 * time.Second)
		defer timer.Stop()
		defer close(watchDone)
		for {
			select {
			case <-workCtx.Done():
				return
			case <-progress:
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(12 * time.Second)
			case <-timer.C:
				timedOut <- struct{}{}
				workCancel()
				return
			}
		}
	}()
	// 50ms windows maintain responsive meters and remain aligned to stereo frames.
	buf := make([]byte, sampleRate/20*8)
	started := false
	for {
		n, err := io.ReadFull(reader, buf)
		if n >= 8 {
			b := buf[:n-n%8]
			c.mu.Lock()
			gain := c.state.Gain
			c.mu.Unlock()
			in, out, clip := processPCM(b, gain)
			if writer != nil {
				if _, e = writer.Write(b); e != nil {
					break
				}
			}
			select {
			case progress <- struct{}{}:
			default:
			}
			c.mu.Lock()
			if c.session == s && ctx.Err() == nil {
				c.state.Input = in
				c.state.Output = out
				c.state.Clipping = clip
				if !started {
					if mode == "stream" {
						if !c.state.Connected {
							c.state.Message = "Conectando ao Icecast..."
						}
					} else {
						c.state.Message = "Monitorando entrada"
					}
					started = true
				}
			}
			c.mu.Unlock()
		}
		if err != nil || workCtx.Err() != nil {
			break
		}
	}
	if writer != nil {
		writer.Close()
	}
	workCancel()
	_ = capCmd.Wait()
	if encDone != nil {
		<-encDone
	}
	<-watchDone
	if ctx.Err() != nil {
		message = "Sessão encerrada"
		return
	}
	select {
	case <-timedOut:
		message = "Tempo limite sem áudio ou avanço da transmissão. Verifique a fonte ou a conexão."
		return
	default:
	}
	if mode == "stream" {
		if l := encErr.summary(destination); l != "" {
			message = "Transmissão interrompida: " + l
			return
		}
	}
	if l := capErr.summary(destination); l != "" {
		message = "Captura interrompida: " + l
	} else {
		message = "A entrada ou a transmissão foi interrompida."
	}
}

var dshowAudio = regexp.MustCompile(`"([^"]+)"\s+\(audio\)`)
var alsaCard = regexp.MustCompile(`(?m)^card\s+(\d+):\s+(.+?),\s+device\s+(\d+):\s+([^\r\n]+)`)

func devicesFor(ffmpeg, configured string) []Device {
	var list []Device
	add := func(driver, input, name string) {
		id := driver + ":" + input
		for _, d := range list {
			if d.ID == id {
				return
			}
		}
		list = append(list, Device{ID: id, Name: name, Driver: driver, Input: input})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	if runtime.GOOS == "windows" {
		if configured != "" {
			add("dshow", "audio="+configured, configured)
		}
		if ffmpeg != "" {
			o, _ := hiddenCommand(ctx, ffmpeg, "-hide_banner", "-list_devices", "true", "-f", "dshow", "-i", "dummy").CombinedOutput()
			for _, m := range dshowAudio.FindAllStringSubmatch(string(o), -1) {
				add("dshow", "audio="+m[1], m[1])
			}
		}
	} else {
		if out, e := hiddenCommand(ctx, "pactl", "list", "short", "sources").Output(); e == nil {
			add("pulse", "default", "Entrada padrão (PulseAudio / PipeWire)")
			for _, line := range strings.Split(string(out), "\n") {
				f := strings.Split(line, "\t")
				if len(f) >= 2 && f[1] != "" {
					add("pulse", f[1], f[1])
				}
			}
		} else if ffmpeg != "" {
			o, _ := hiddenCommand(ctx, ffmpeg, "-hide_banner", "-sources", "pulse").CombinedOutput()
			for _, l := range strings.Split(string(o), "\n") {
				if strings.HasPrefix(l, "  ") || strings.HasPrefix(l, "* ") {
					f := strings.Fields(l)
					if len(f) > 0 {
						i := 0
						if f[0] == "*" {
							i = 1
						}
						if len(f) > i {
							add("pulse", f[i], strings.TrimSpace(l))
						}
					}
				}
			}
		}
		add("alsa", "default", "Entrada padrão (ALSA)")
		if o, e := hiddenCommand(ctx, "arecord", "-l").Output(); e == nil {
			for _, m := range alsaCard.FindAllStringSubmatch(string(o), -1) {
				add("alsa", "plughw:"+m[1]+","+m[3], m[2]+" — "+m[4])
			}
		}
	}
	if runtime.GOOS != "windows" {
		add("test", "tone", "Sinal de teste (sem microfone)")
	}
	return list
}

var batAudio = regexp.MustCompile(`(?i)-i\s+audio="([^"]+)"`)
var batDestination = regexp.MustCompile(`(?i)icecast://[^\s"]+`)
var batFFmpeg = regexp.MustCompile(`(?im)^set\s+"FFMPEG=([^"]+)"`)

func loadBat() (string, string, string) {
	exe, _ := os.Executable()
	paths := []string{"radio_init.bat", filepath.Join(filepath.Dir(exe), "radio_init.bat"), filepath.Join(filepath.Dir(exe), "..", "radio_init.bat")}
	for _, p := range paths {
		b, e := os.ReadFile(p)
		if e != nil {
			continue
		}
		s := string(b)
		var destination, device, ffmpeg string
		destination = batDestination.FindString(s)
		if !validDestination(destination) {
			destination = ""
		}
		if m := batAudio.FindStringSubmatch(s); len(m) > 1 {
			device = m[1]
		}
		if m := batFFmpeg.FindStringSubmatch(s); len(m) > 1 {
			ffmpeg = m[1]
		}
		return destination, device, ffmpeg
	}
	return "", "", ""
}
func findFFmpeg(preferred string) string {
	exe, _ := os.Executable()
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	for _, p := range []string{preferred, filepath.Join(filepath.Dir(exe), name), filepath.Join(".", name)} {
		if p != "" {
			if f, e := os.Stat(p); e == nil && !f.IsDir() {
				a, _ := filepath.Abs(p)
				return a
			}
		}
	}
	if p, e := exec.LookPath(name); e == nil {
		return p
	}
	if runtime.GOOS == "windows" {
		var found string
		_ = filepath.WalkDir(`C:\ffmpeg`, func(p string, d fs.DirEntry, e error) error {
			if e != nil {
				return nil
			}
			if !d.IsDir() && strings.EqualFold(d.Name(), "ffmpeg.exe") {
				found = p
				return fs.SkipAll
			}
			return nil
		})
		return found
	}
	return ""
}

func openBrowser(u string) {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = hiddenCommand(context.Background(), "rundll32", "url.dll,FileProtocolHandler", u)
	} else {
		cmd = exec.Command("xdg-open", u)
	}
	_ = cmd.Start()
	if cmd.Process != nil {
		go cmd.Wait()
	}
}

func writeJSON(w http.ResponseWriter, code int, x any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(x)
}

func createHandler(c *Controller, token string, quit func()) http.Handler {
	mux := http.NewServeMux()
	web, _ := fs.Sub(assets, "web")
	server := http.FileServer(http.FS(web))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			page, _ := fs.ReadFile(web, "index.html")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(bytes.ReplaceAll(page, []byte("__CSRF_TOKEN__"), []byte(token)))
			return
		}
		server.ServeHTTP(w, r)
	})
	authorized := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Radio-Token") != token {
				writeJSON(w, 403, map[string]string{"error": "Acesso negado"})
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("GET /api/status", authorized(func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, c.status()) }))
	mux.HandleFunc("GET /api/devices", authorized(func(w http.ResponseWriter, r *http.Request) {
		refresh := r.URL.Query().Get("refresh") == "1"
		c.mu.Lock()
		ffmpeg, preferred := c.ffmpeg, c.device
		preferredID := c.prefs.DeviceID
		devices := append([]Device(nil), c.devices...)
		c.mu.Unlock()
		if refresh || len(devices) == 0 {
			devices = devicesFor(ffmpeg, preferred)
			c.mu.Lock()
			c.devices = devices
			c.mu.Unlock()
		}
		writeJSON(w, 200, map[string]any{"devices": devices, "preferred": preferred, "preferredId": preferredID})
	}))
	mux.HandleFunc("POST /api/gain", authorized(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Gain float64 `json:"gain"`
		}
		if e := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); e != nil {
			writeJSON(w, 400, map[string]string{"error": "Ganho inválido"})
			return
		}
		if e := c.setGain(req.Gain); e != nil {
			writeJSON(w, 400, map[string]string{"error": e.Error()})
			return
		}
		writeJSON(w, 200, c.status())
	}))
	mux.HandleFunc("POST /api/device", authorized(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Device string `json:"device"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req) != nil {
			writeJSON(w, 400, map[string]string{"error": "Fonte inválida"})
			return
		}
		if e := c.selectDevice(req.Device); e != nil {
			writeJSON(w, 400, map[string]string{"error": e.Error()})
			return
		}
		writeJSON(w, 200, c.status())
	}))
	mux.HandleFunc("POST /api/autostart", authorized(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Enabled bool   `json:"enabled"`
			Device  string `json:"device"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req) != nil {
			writeJSON(w, 400, map[string]string{"error": "Configuração inválida"})
			return
		}
		if e := c.configureAuto(req.Enabled, req.Device); e != nil {
			writeJSON(w, 400, map[string]string{"error": e.Error()})
			return
		}
		writeJSON(w, 200, c.status())
	}))

	mux.HandleFunc("POST /api/start", authorized(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Device      string `json:"device"`
			Mode        string `json:"mode"`
			Destination string `json:"destination"`
		}
		if e := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); e != nil {
			writeJSON(w, 400, map[string]string{"error": "Dados inválidos"})
			return
		}
		if e := c.start(req.Device, req.Mode, req.Destination); e != nil {
			writeJSON(w, 400, map[string]string{"error": e.Error()})
			return
		}
		writeJSON(w, 200, c.status())
	}))
	mux.HandleFunc("POST /api/stop", authorized(func(w http.ResponseWriter, r *http.Request) { c.stop(); writeJSON(w, 200, c.status()) }))
	mux.HandleFunc("POST /api/quit", authorized(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.session != nil || c.state.AutoActive {
			writeJSON(w, 409, map[string]string{"error": "Pare a sessão antes de encerrar o aplicativo."})
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
		if quit != nil {
			quit()
		}
	}))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil || host != "127.0.0.1" {
			http.Error(w, "Acesso apenas local", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'")
		mux.ServeHTTP(w, r)
	})
}
func main() {
	runtime.LockOSThread()
	if runtime.GOOS == "windows" {
		runStationWindows()
		return
	}
	destination, device, preferred := loadBat()
	c := newController(findFFmpeg(preferred), destination, device)
	c.initPreferences(preferencePath())
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	mode := ""
	for _, arg := range os.Args[1:] {
		if arg == "--browser" {
			mode = "browser"
		}
		if arg == "--autostart" {
			mode = "autostart"
		}
	}
	release, e := acquireInstance()
	if e != nil {
		showAppError(e.Error())
		return
	}
	defer release()
	runWebApp(c, ctx, cancel, mode == "browser")
	c.shutdown()
}

func runWebApp(c *Controller, ctx context.Context, cancel context.CancelFunc, browserOnly bool) {
	raw := make([]byte, 24)
	if _, e := rand.Read(raw); e != nil {
		showAppError(e.Error())
		return
	}
	token := hex.EncodeToString(raw)
	port := "0"
	if p := os.Getenv("RADIO_RUY_PORT"); p != "" {
		if n, e := strconv.Atoi(p); e == nil && n >= 1024 && n <= 65535 {
			port = p
		}
	}
	listener, e := net.Listen("tcp", "127.0.0.1:"+port)
	if e != nil {
		showAppError("Não foi possível abrir o painel local: " + e.Error())
		return
	}
	u := "http://" + listener.Addr().String()
	fmt.Println("Rádio Liderança — Painel local:", u)
	srv := &http.Server{Handler: createHandler(c, token, cancel), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if e := srv.Serve(listener); e != nil && !errors.Is(e, http.ErrServerClosed) {
			log.Print(e)
			cancel()
		}
	}()
	go func() {
		<-ctx.Done()
		shutdownCtx, finish := context.WithTimeout(context.Background(), 3*time.Second)
		defer finish()
		_ = srv.Shutdown(shutdownCtx)
	}()
	if !browserOnly && os.Getenv("RADIO_RUY_NO_BROWSER") != "1" && runEmbeddedDesktop(u, ctx, cancel, c) {
		cancel()
	} else {
		if os.Getenv("RADIO_RUY_NO_BROWSER") != "1" {
			openBrowser(u)
		}
		<-ctx.Done()
	}
	<-done
}
