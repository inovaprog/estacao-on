package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRecordingFolderChangePreservesHistory(t *testing.T) {
	current, second, third := t.TempDir(), t.TempDir(), t.TempDir()
	config := filepath.Join(t.TempDir(), "station.json")
	s := fixtureStation()
	s.ArchiveDir = current
	original := filepath.Join(current, "original.txt")
	if err := os.WriteFile(original, []byte("acervo existente"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, change := range []struct {
		next string
		want []string
	}{
		{second, []string{current}},
		{third, []string{second, current}},
		{current, []string{third, second}},
	} {
		if err := s.configureRecordingFolder(change.next, config, false); err != nil {
			t.Fatal(err)
		}
		if got := s.previousRecordingRoots(config); !reflect.DeepEqual(got, change.want) {
			t.Fatalf("previous folders after %q: got %v, want %v", change.next, got, change.want)
		}
	}
	if err := s.configureRecordingFolder(filepath.Join(current, "ausente"), config, false); err == nil || s.ArchiveDir != current {
		t.Fatalf("invalid directory was saved: %v", err)
	}
	if err := s.configureRecordingFolder(original, config, false); err == nil {
		t.Fatal("accepted a file as a recording folder")
	}
	if err := writeStation(config, s); err != nil {
		t.Fatal(err)
	}
	reloaded, err := readStation(config, "", nil)
	if err != nil || !reflect.DeepEqual(reloaded.PreviousArchiveDirs, []string{third, second}) {
		t.Fatalf("history lost on restart: %+v, %v", reloaded.PreviousArchiveDirs, err)
	}
	if audio, err := os.ReadFile(original); err != nil || string(audio) != "acervo existente" {
		t.Fatalf("old archive was altered: %q, %v", audio, err)
	}
}
