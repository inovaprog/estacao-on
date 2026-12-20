package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsMP3Name(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"Programa da manhã", "Programa da manhã.mp3"},
		{"Plantão.MP3", "Plantão.MP3"},
		{"Episódio 1.2", "Episódio 1.2.mp3"},
	} {
		if got, err := windowsMP3Name(tc.input); err != nil || got != tc.want {
			t.Fatalf("%q: got %q, %v", tc.input, got, err)
		}
	}
	for _, invalid := range []string{"", "..", "CON.mp3", "com¹.anything", "programa?", "../fora", "final.", "espaço ", strings.Repeat("a", 256)} {
		if _, err := windowsMP3Name(invalid); err == nil {
			t.Fatalf("accepted %q", invalid)
		}
	}
}

func TestArchiveOutputRequiresOverwriteConfirmation(t *testing.T) {
	dir := t.TempDir()
	target, tmp := filepath.Join(dir, "programa.mp3"), filepath.Join(dir, "arquivo.tmp")
	if err := os.WriteFile(target, []byte("anterior"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tmp, []byte("novo áudio"), 0600); err != nil {
		t.Fatal(err)
	}
	out := archiveOutput{path: target}
	if err := out.publish(tmp); !errors.Is(err, os.ErrExist) {
		t.Fatalf("unconfirmed overwrite: %v", err)
	}
	var err error
	if out.confirmed, err = os.Lstat(target); err != nil {
		t.Fatal(err)
	}
	if err := out.publish(tmp); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(target); err != nil || string(b) != "novo áudio" {
		t.Fatalf("file not published: %q, %v", b, err)
	}
}
