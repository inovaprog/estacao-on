package main

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// One installation, one editable file beside the executable. Audio encoding
// is deliberately fixed to the proven V5/V6 settings in this release.
type StationConfig struct {
	SchemaVersion       int      `json:"schemaVersion"`
	StationName         string   `json:"stationName"`
	DeviceID            string   `json:"deviceId"`
	Destination         string   `json:"icecastUrl"`
	FFmpegPath          string   `json:"ffmpegPath"`
	Gain                float64  `json:"gainDb"`
	AutoStart           bool     `json:"startWithWindows"`
	AutoTransmit        bool     `json:"transmitOnOpen"`
	ArchiveDir          string   `json:"archiveDir"`
	PreviousArchiveDirs []string `json:"previousArchiveDirs,omitempty"`
	RetentionDays       int      `json:"retentionDays"`
	BitrateKbps         int      `json:"bitrateKbps"`
	SampleRate          int      `json:"sampleRate"`
	Channels            int      `json:"channels"`
	Theme               string   `json:"theme"`
	MigrateLegacy       bool     `json:"importLegacyPreferences"`
}

func defaultStation() StationConfig {
	return StationConfig{SchemaVersion: 1, StationName: "Rádio Liderança", AutoTransmit: true,
		ArchiveDir: `%LOCALAPPDATA%\Radio Lideranca\Gravacoes`, RetentionDays: 30, BitrateKbps: 128, SampleRate: 44100, Channels: 2, Theme: "light", MigrateLegacy: true}
}

func stationForLaunch(path, legacyPath string, fallback func() (string, string, string)) (StationConfig, bool, error) {
	if path != "" {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			destination, device, ffmpeg := fallback()
			if !validDestination(destination) || strings.TrimSpace(device) == "" {
				clean := defaultStation()
				clean.StationName = "Minha rádio"
				clean.ArchiveDir = `%LOCALAPPDATA%\Estacao On\Gravacoes`
				clean.FFmpegPath = ffmpeg
				clean.AutoTransmit = false
				clean.MigrateLegacy = false
				return clean, true, nil
			}
			fallback = func() (string, string, string) { return destination, device, ffmpeg }
		}
	}
	settings, err := readStation(path, legacyPath, fallback)
	return settings, false, err
}
func stationPath() string {
	exe, e := os.Executable()
	if e != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), "station.json")
}
func (s StationConfig) validate() error {
	if s.SchemaVersion != 1 {
		return errors.New("Versão do arquivo station.json não suportada.")
	}
	if strings.TrimSpace(s.StationName) == "" || len([]rune(s.StationName)) > 100 {
		return errors.New("Informe o nome da rádio (até 100 caracteres).")
	}
	if !validDestination(s.Destination) {
		return errors.New("Confira o endereço Icecast em station.json.")
	}
	if !strings.HasPrefix(s.DeviceID, "dshow:audio=") || strings.TrimSpace(strings.TrimPrefix(s.DeviceID, "dshow:audio=")) == "" {
		return errors.New("Informe a fonte DirectShow no arquivo station.json.")
	}
	if math.IsNaN(s.Gain) || math.IsInf(s.Gain, 0) || s.Gain < -30 || s.Gain > 18 {
		return errors.New("O ganho deve estar entre -30 e +18 dB.")
	}
	if s.RetentionDays != 30 || s.BitrateKbps != 128 || s.SampleRate != 44100 || s.Channels != 2 {
		return errors.New("Mantenha os parâmetros compatíveis: MP3 128 kbps, 44,1 kHz, estéreo e 30 dias.")
	}
	if strings.TrimSpace(s.ArchiveDir) == "" {
		return errors.New("Informe a pasta das gravações.")
	}
	if s.Theme != "light" && s.Theme != "dark" {
		return errors.New("Tema inválido em station.json.")
	}
	return nil
}

func writeStation(path string, s StationConfig) error {
	if path == "" {
		return errors.New("Caminho de configuração indisponível.")
	}
	if e := s.validate(); e != nil {
		return e
	}
	b, e := json.MarshalIndent(s, "", "  ")
	if e != nil {
		return errors.New("Configuração inválida.")
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".station-*.tmp")
	if e != nil {
		return errors.New("Não foi possível escrever station.json. Confira a permissão da pasta.")
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(append(b, '\n')); e != nil {
		f.Close()
		return errors.New("Não foi possível salvar station.json.")
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return errors.New("Não foi possível salvar station.json.")
	}
	if e = f.Close(); e != nil {
		return errors.New("Não foi possível salvar station.json.")
	}
	if e = os.Rename(f.Name(), path); e != nil {
		return errors.New("Não foi possível substituir station.json. Confira a permissão da pasta.")
	}
	return nil
}

type legacyPrefs struct {
	DeviceID  *string  `json:"deviceId"`
	Gain      *float64 `json:"gain"`
	AutoStart *bool    `json:"autoStart"`
}

// Called only once per new installation. Never edits the legacy settings or
// radio_init.bat. An unreadable/invalid legacy file must not silently replace
// the operator's real configuration with defaults.
func migrateLegacy(s *StationConfig, legacyPath string) error {
	if !s.MigrateLegacy {
		return nil
	}
	if legacyPath != "" {
		b, e := os.ReadFile(legacyPath)
		if e != nil && !os.IsNotExist(e) {
			return errors.New("Não foi possível ler as preferências da versão anterior.")
		}
		if e == nil {
			var old legacyPrefs
			if json.Unmarshal(b, &old) != nil {
				return errors.New("As preferências antigas estão inválidas. Nenhuma configuração foi sobrescrita.")
			}
			if old.DeviceID != nil && strings.HasPrefix(*old.DeviceID, "dshow:audio=") && strings.TrimSpace(strings.TrimPrefix(*old.DeviceID, "dshow:audio=")) != "" {
				s.DeviceID = *old.DeviceID
			}
			if old.Gain != nil {
				s.Gain = *old.Gain
			}
			if old.AutoStart != nil {
				s.AutoStart = *old.AutoStart
			}
		}
	}
	s.MigrateLegacy = false
	return nil
}

func readStation(path, legacyPath string, fallback func() (string, string, string)) (StationConfig, error) {
	s := defaultStation()
	if path == "" {
		return s, errors.New("Não foi possível localizar station.json.")
	}
	b, e := os.ReadFile(path)
	create := os.IsNotExist(e)
	if create {
		destination, device, ffmpeg := fallback()
		s.Destination, s.FFmpegPath = destination, ffmpeg
		if device != "" {
			s.DeviceID = "dshow:audio=" + device
		}
	} else {
		if e != nil {
			return s, errors.New("Não foi possível ler station.json.")
		}
		// Reject malformed JSON without leaking URL/password in parser errors.
		if json.Unmarshal(b, &s) != nil {
			return s, errors.New("station.json inválido. Não foi sobrescrito.")
		}
	}
	migrate := s.MigrateLegacy
	if e = migrateLegacy(&s, legacyPath); e != nil {
		return s, e
	}
	if e = s.validate(); e != nil {
		return s, e
	}
	if create || migrate {
		if e = writeStation(path, s); e != nil {
			return s, e
		}
	}
	return s, nil
}

var winEnv = regexp.MustCompile(`%([A-Za-z_][A-Za-z0-9_]*)%`)

func stationFilePath(value, configPath string) string {
	if value == "" {
		return ""
	}
	p := winEnv.ReplaceAllStringFunc(value, func(s string) string {
		v, ok := os.LookupEnv(s[1 : len(s)-1])
		if ok {
			return v
		}
		return s
	})
	if !filepath.IsAbs(p) {
		p = filepath.Join(filepath.Dir(configPath), p)
	}
	return p
}

func (c *Controller) bindStation(path string, s StationConfig) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stationCfg = &s
	c.stationPath = path
	c.prefPath = path // existing preference paths continue to indicate persistence
	c.prefs = Preferences{DeviceID: s.DeviceID, Gain: s.Gain, AutoStart: s.AutoStart}
	c.state.PreferredDevice = s.DeviceID
	c.state.Gain = s.Gain
	c.state.AutoStart = s.AutoStart
	c.state.AutoSupported = true
	c.state.AutoConfigured = validDestination(s.Destination)
	c.devices = []Device{{ID: s.DeviceID, Name: strings.TrimPrefix(s.DeviceID, "dshow:audio="), Driver: "dshow", Input: strings.TrimPrefix(s.DeviceID, "dshow:")}}
}
func (c *Controller) stationSnapshot() (StationConfig, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stationCfg == nil {
		return defaultStation(), ""
	}
	return *c.stationCfg, c.stationPath
}
func (c *Controller) autoTransmit() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stationCfg == nil || c.stationCfg.AutoTransmit
}
func (c *Controller) storePreferences(path string, old, p Preferences) error {
	// Only copy changed values, so a staged setup change (takes effect on
	// restart) cannot be overwritten by a live volume adjustment.
	c.mu.Lock()
	if c.stationCfg == nil {
		c.mu.Unlock()
		return writePreferences(path, p)
	}
	s := *c.stationCfg
	sp := c.stationPath
	c.mu.Unlock()
	if p.Gain != old.Gain {
		s.Gain = p.Gain
	}
	if p.DeviceID != old.DeviceID {
		s.DeviceID = p.DeviceID
	}
	if p.AutoStart != old.AutoStart {
		s.AutoStart = p.AutoStart
	}
	if e := writeStation(sp, s); e != nil {
		return e
	}
	c.mu.Lock()
	c.stationCfg = &s
	c.mu.Unlock()
	return nil
}
func (c *Controller) saveStation(s StationConfig) error {
	c.prefMu.Lock()
	defer c.prefMu.Unlock()
	_, p := c.stationSnapshot()
	if e := writeStation(p, s); e != nil {
		return e
	}
	c.mu.Lock()
	c.stationCfg = &s
	c.mu.Unlock()
	return nil
}
