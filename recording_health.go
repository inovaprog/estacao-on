package main

import (
	"fmt"
	"strings"
	"time"
)

const lowRecordingDisk = 2_000_000_000
const recordingStall = 15 * time.Second

type recordingDisk struct {
	checked, available bool
	bytes              uint64
}

type recordingPanel struct {
	title, detail, saved, disk  string
	alert, recording, diskAlert bool
}

func recordingTimestamp(ns int64) time.Time {
	if ns == 0 {
		return time.Time{}
	}
	return time.Unix(0, ns)
}

func recordingHealth(s Status, disk recordingDisk, now, started, lastWrite, lastSaved time.Time) recordingPanel {
	p := recordingPanel{title: "Aguardando", detail: s.RecordMessage, saved: "Último: —", disk: "Verificando..."}
	if !lastSaved.IsZero() {
		p.saved = "Último: " + lastSaved.In(now.Location()).Format("02/01 15:04")
	}
	if s.Recording {
		p.title, p.detail, p.recording = "Gravando", "Histórico dos últimos 30 dias", true
	}
	lastProgress := lastWrite
	if lastProgress.IsZero() {
		lastProgress = started
	}
	switch {
	case strings.Contains(s.RecordMessage, "Falha"), strings.Contains(s.RecordMessage, "interrompida"):
		p.title, p.alert, p.recording = "Atenção", true, false
	case !lastProgress.IsZero() && now.Sub(lastProgress) >= recordingStall:
		p.title, p.detail, p.alert, p.recording = "Atenção", "Gravação sem avanço. Confira a entrada e o disco.", true, false
	}
	switch {
	case disk.checked && !disk.available:
		p.disk, p.diskAlert = "Disco indisponível", true
	case disk.available:
		p.disk = fmt.Sprintf("%.1f GB livres", float64(disk.bytes)/1e9)
		if disk.bytes < lowRecordingDisk {
			p.disk, p.diskAlert = fmt.Sprintf("%.1f GB · baixo", float64(disk.bytes)/1e9), true
		}
	}
	return p
}
