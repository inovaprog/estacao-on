package main

import (
	"strings"
	"testing"
	"time"
)

func TestRecordingHealth(t *testing.T) {
	now := time.Date(2026, 12, 20, 13, 20, 0, 0, time.UTC)
	healthy := Status{Recording: true, Running: true, Connected: false}
	disk := recordingDisk{checked: true, available: true, bytes: lowRecordingDisk - 500_000_000}
	p := recordingHealth(healthy, disk, now, now, now, now.Add(-time.Minute))
	if !p.recording || p.alert || !p.diskAlert || p.saved != "Último: 20/12 13:19" {
		t.Fatalf("recording during an Icecast outage: %+v", p)
	}
	p = recordingHealth(healthy, recordingDisk{checked: true}, now, now, now.Add(-recordingStall), time.Time{})
	if p.recording || !p.alert || !p.diskAlert || !strings.Contains(p.detail, "sem avanço") {
		t.Fatalf("stalled recording with unavailable disk: %+v", p)
	}
	p = recordingHealth(Status{RecordMessage: "Falha na gravação. Confira o disco."}, disk, now, now, time.Time{}, time.Time{})
	if !p.alert || !strings.HasPrefix(p.detail, "Falha") {
		t.Fatalf("writing error: %+v", p)
	}
}
