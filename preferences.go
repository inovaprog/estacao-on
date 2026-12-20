package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type Preferences struct {
	DeviceID  string  `json:"deviceId"`
	Gain      float64 `json:"gain"`
	AutoStart bool    `json:"autoStart"`
}

func preferencePath() string {
	d, e := os.UserConfigDir()
	if e != nil {
		return ""
	}
	return filepath.Join(d, "Rádio Liderança", "settings.json")
}

func readPreferences(path string) Preferences {
	var p Preferences
	if b, e := os.ReadFile(path); e == nil {
		if json.Unmarshal(b, &p) != nil {
			return Preferences{}
		}
	}
	if math.IsNaN(p.Gain) || math.IsInf(p.Gain, 0) || p.Gain < -30 || p.Gain > 18 {
		p.Gain = 0
	}
	return p
}

func writePreferences(path string, p Preferences) error {
	if path == "" {
		return nil
	}
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return e
	}
	b, e := json.MarshalIndent(p, "", "  ")
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".settings-*.tmp")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), path)
}

func (c *Controller) initPreferences(path string) {
	p := readPreferences(path)
	if runtime.GOOS == "windows" && !strings.HasPrefix(p.DeviceID, "dshow:audio=") && c.device != "" {
		p.DeviceID = "dshow:audio=" + c.device
	}
	c.mu.Lock()
	c.prefPath = path
	c.prefs = p
	c.state.Gain = p.Gain
	c.state.PreferredDevice = p.DeviceID
	c.state.AutoStart = p.AutoStart && runtime.GOOS == "windows"
	c.state.AutoSupported = runtime.GOOS == "windows"
	c.state.AutoConfigured = validDestination(c.batDestination)
	c.mu.Unlock()
}

func (c *Controller) saveGain(g float64) error {
	if math.IsNaN(g) || math.IsInf(g, 0) || g < -30 || g > 18 {
		return errors.New("Ganho deve estar entre -30 e +18 dB")
	}
	c.prefMu.Lock()
	defer c.prefMu.Unlock()
	c.mu.Lock()
	p, path := c.prefs, c.prefPath
	old := p
	c.state.Gain = g
	c.mu.Unlock()
	if p.Gain == g {
		return nil
	}
	p.Gain = g
	if e := c.storePreferences(path, old, p); e != nil {
		return errors.New("Ganho ajustado, mas não foi possível salvar a configuração")
	}
	c.mu.Lock()
	c.prefs = p
	c.mu.Unlock()
	return nil
}

func (c *Controller) selectDevice(id string) error {
	c.prefMu.Lock()
	defer c.prefMu.Unlock()
	c.mu.Lock()
	var d *Device
	for _, v := range c.devices {
		if v.ID == id {
			x := v
			d = &x
			break
		}
	}
	p, path := c.prefs, c.prefPath
	old := p
	enabled := c.state.AutoStart
	c.mu.Unlock()
	if d == nil {
		return errors.New("Fonte de áudio inválida")
	}
	if d.Driver == "test" && enabled {
		// Testing never replaces a configured automatic broadcast source.
		return nil
	}
	if p.DeviceID == id {
		return nil
	}
	p.DeviceID = id
	if e := c.storePreferences(path, old, p); e != nil {
		return errors.New("Não foi possível salvar a fonte de áudio")
	}
	c.mu.Lock()
	c.prefs = p
	c.state.PreferredDevice = id
	c.mu.Unlock()
	return nil
}

func (c *Controller) configureAuto(enabled bool, id string) error {
	if runtime.GOOS != "windows" {
		return errors.New("Inicialização automática disponível apenas no Windows")
	}
	c.prefMu.Lock()
	defer c.prefMu.Unlock()
	c.mu.Lock()
	old, path, bat, ffmpeg := c.prefs, c.prefPath, c.batDestination, c.ffmpeg
	activeGain := c.state.Gain
	var d *Device
	for _, v := range c.devices {
		if v.ID == id {
			x := v
			d = &x
			break
		}
	}
	c.mu.Unlock()
	p := old
	p.Gain = activeGain
	if path == "" {
		return errors.New("Não foi possível localizar a pasta de configurações do usuário")
	}
	if enabled {
		if !validDestination(bat) {
			return errors.New("Coloque radio_init.bat ao lado do aplicativo para usar a transmissão automática")
		}
		if ffmpeg == "" {
			return errors.New("FFmpeg não encontrado")
		}
		if d == nil || d.Driver != "dshow" {
			return errors.New("Escolha uma entrada de áudio física do Windows")
		}
		p.DeviceID = id
	}
	p.AutoStart = enabled
	if e := registerAutoStart(enabled); e != nil {
		return e
	}
	if e := c.storePreferences(path, old, p); e != nil {
		_ = registerAutoStart(old.AutoStart)
		return errors.New("Não foi possível salvar a inicialização automática")
	}
	c.mu.Lock()
	c.prefs = p
	c.state.AutoStart = enabled
	c.state.PreferredDevice = p.DeviceID
	// The checkbox controls Windows login only. Stop explicitly cancels
	// the current session and its reconnection attempts.
	c.mu.Unlock()
	return nil
}

func (c *Controller) refreshDevices() []Device {
	c.mu.Lock()
	f, configured := c.ffmpeg, c.device
	c.mu.Unlock()
	ds := devicesFor(f, configured)
	c.mu.Lock()
	c.devices = ds
	c.mu.Unlock()
	return ds
}

func (c *Controller) beginAuto(parent context.Context) {
	c.beginAutoWith(parent, c.refreshDevices, false)
}

func (c *Controller) beginAutoOnOpen(parent context.Context) {
	c.beginAutoWith(parent, c.refreshDevices, true)
}

// The first attempt is immediate; only subsequent attempts wait for backoff.
// onOpen is the Windows appliance behavior, independent of login registration.
func (c *Controller) beginAutoWith(parent context.Context, refresh func() []Device, onOpen bool) {
	c.mu.Lock()
	if c.autoCancel != nil || c.session != nil || parent.Err() != nil {
		c.mu.Unlock()
		return
	}
	if !onOpen && !c.state.AutoStart {
		c.mu.Unlock()
		return
	}
	if !c.state.FFmpegFound || !c.state.AutoConfigured || !strings.HasPrefix(c.prefs.DeviceID, "dshow:audio=") || strings.TrimSpace(strings.TrimPrefix(c.prefs.DeviceID, "dshow:audio=")) == "" {
		c.state.Message = "Confira o FFmpeg, a fonte de áudio e o radio_init.bat."
		c.mu.Unlock()
		return
	}
	id := c.prefs.DeviceID
	ctx, cancel := context.WithCancel(parent)
	c.autoCancel = cancel
	c.state.AutoActive = true
	c.state.Message = "Aguardando a entrada de áudio e a rede..."
	c.mu.Unlock()
	go func() {
		delay := time.Duration(0)
		for {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			if ctx.Err() != nil {
				return
			}
			refresh()
			c.mu.Lock()
			if ctx.Err() != nil || !c.state.AutoActive {
				c.mu.Unlock()
				return
			}
			// Always use the imported BAT destination, not a test or manual override.
			e := c.startLocked(id, "stream", c.batDestination)
			s := c.session
			if e != nil {
				c.state.Message = "Aguardando fonte de áudio. Nova tentativa em 10 segundos."
			}
			c.mu.Unlock()
			if e == nil && s != nil {
				select {
				case <-ctx.Done():
					return
				case <-s.done:
				}
				c.mu.Lock()
				if ctx.Err() == nil && c.state.AutoActive {
					c.state.Message += " Nova tentativa em 10 segundos."
				}
				c.mu.Unlock()
			}
			delay = 10 * time.Second
		}
	}()
}

func (c *Controller) shutdown() {
	c.mu.Lock()
	s := c.session
	c.mu.Unlock()
	c.stop()
	if s != nil {
		select {
		case <-s.done:
		case <-time.After(3 * time.Second):
		}
	}
}
