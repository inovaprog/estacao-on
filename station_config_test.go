package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const fixtureURL = "icecast://source:synthetic@127.0.0.1:8000/test"

func fixtureStation() StationConfig {
	s := defaultStation()
	s.Destination = fixtureURL
	s.DeviceID = "dshow:audio=BAT input"
	s.FFmpegPath = `C:\ffmpeg\bin\ffmpeg.exe`
	return s
}
func TestStationMigrationPreservesLegacy(t *testing.T) {
	dir := t.TempDir()
	p, legacy := filepath.Join(dir, "station.json"), filepath.Join(dir, "settings.json")
	before := []byte(`{"deviceId":"dshow:audio=USB CODEC ","gain":6.5,"autoStart":true}`)
	if e := os.WriteFile(legacy, before, 0600); e != nil {
		t.Fatal(e)
	}
	original := fixtureStation()
	if e := writeStation(p, original); e != nil {
		t.Fatal(e)
	}
	doNotFallback := func() (string, string, string) { t.Fatal("existing station file must prevail"); return "", "", "" }
	got, e := readStation(p, legacy, doNotFallback)
	if e != nil {
		t.Fatal(e)
	}
	if got.Destination != original.Destination || got.FFmpegPath != original.FFmpegPath || got.ArchiveDir != original.ArchiveDir || got.DeviceID != "dshow:audio=USB CODEC " || got.Gain != 6.5 || !got.AutoStart || !got.AutoTransmit || got.MigrateLegacy {
		t.Fatal("settings did not migrate correctly")
	}
	b, e := os.ReadFile(legacy)
	if e != nil || string(b) != string(before) {
		t.Fatal("legacy file changed")
	}
	if e := os.WriteFile(legacy, []byte(`{"gain":0}`), 0600); e != nil {
		t.Fatal(e)
	}
	reopened, e := readStation(p, legacy, doNotFallback)
	if e != nil || !reflect.DeepEqual(reopened, got) {
		t.Fatal("migration repeated or config lost")
	}
	c := newController("", got.Destination, "")
	c.bindStation(p, got)
	staged := got
	staged.DeviceID = "dshow:audio=Another input"
	staged.AutoStart = false
	if e := c.saveStation(staged); e != nil {
		t.Fatal(e)
	}
	if e := c.saveGain(7); e != nil {
		t.Fatal(e)
	}
	reopened, e = readStation(p, legacy, doNotFallback)
	if e != nil || reopened.Gain != 7 || reopened.DeviceID != staged.DeviceID || reopened.AutoStart != staged.AutoStart || reopened.Destination != got.Destination {
		t.Fatal("live gain overwrote staged settings")
	}
}
func TestStationRejectsBadLegacyWithoutWriting(t *testing.T) {
	p := filepath.Join(t.TempDir(), "station.json")
	legacy := filepath.Join(filepath.Dir(p), "settings.json")
	if e := writeStation(p, fixtureStation()); e != nil {
		t.Fatal(e)
	}
	b, _ := os.ReadFile(p)
	os.WriteFile(legacy, []byte(`{"gain":broken}`), 0600)
	_, e := readStation(p, legacy, nil)
	if e == nil || strings.Contains(e.Error(), fixtureURL) {
		t.Fatal("invalid legacy should be rejected safely")
	}
	after, _ := os.ReadFile(p)
	if string(b) != string(after) {
		t.Fatal("config overwritten on invalid migration")
	}
}
func TestStationFallbackFromBAT(t *testing.T) {
	p := filepath.Join(t.TempDir(), "station.json")
	cfg, e := readStation(p, "", func() (string, string, string) { return fixtureURL, "USB Audio CODEC", `C:\ffmpeg\bin\ffmpeg.exe` })
	if e != nil || cfg.Destination != fixtureURL || cfg.DeviceID != "dshow:audio=USB Audio CODEC" || cfg.MigrateLegacy {
		t.Fatal("BAT fallback failed")
	}
	if _, e := os.Stat(p); e != nil {
		t.Fatal("config not saved")
	}
}

func TestStationForLaunchOnCleanInstallation(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "station.json")
	legacy := filepath.Join(root, "settings.json")
	if err := os.WriteFile(legacy, []byte(`{"deviceId":"dshow:audio=Outro dispositivo"}`), 0600); err != nil {
		t.Fatal(err)
	}
	fallback := func() (string, string, string) { return "", "", "" }
	cfg, fresh, err := stationForLaunch(path, legacy, fallback)
	if err != nil || !fresh || cfg.Destination != "" || cfg.DeviceID != "" || cfg.AutoTransmit || cfg.MigrateLegacy {
		t.Fatalf("unexpected first setup: %+v, fresh=%t, err=%v", cfg, fresh, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("first setup prematurely wrote station.json: %v", err)
	}
	cfg.DeviceID, cfg.Destination = "dshow:audio=Entrada de teste", "icecast://source:fixture@localhost:8000/live"
	if err := writeStation(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, fresh, err := stationForLaunch(path, legacy, fallback)
	if err != nil || fresh || !reflect.DeepEqual(got, cfg) {
		t.Fatalf("subsequent launch changed the saved setup: %+v, fresh=%t, err=%v", got, fresh, err)
	}
}
