package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func recordingFolderKey(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	return path
}

func (s StationConfig) previousRecordingRoots(configPath string) []string {
	seen := map[string]bool{recordingFolderKey(stationFilePath(s.ArchiveDir, configPath)): true}
	var roots []string
	for _, value := range s.PreviousArchiveDirs {
		root := stationFilePath(strings.TrimSpace(value), configPath)
		if root == "" || winEnv.MatchString(root) || seen[recordingFolderKey(root)] {
			continue
		}
		roots = append(roots, root)
		seen[recordingFolderKey(root)] = true
	}
	return roots
}

func (s *StationConfig) configureRecordingFolder(input, configPath string, initial bool) error {
	input = strings.Trim(strings.TrimSpace(input), "\"")
	next := stationFilePath(input, configPath)
	prior := stationFilePath(s.ArchiveDir, configPath)
	if next == "" || winEnv.MatchString(next) {
		return errors.New("Informe uma pasta de gravações válida.")
	}
	key := recordingFolderKey(next)
	if recordingFolderKey(prior) == key && !initial {
		return nil
	}
	if initial && recordingFolderKey(prior) == key {
		if err := os.MkdirAll(next, 0700); err != nil {
			return errors.New("Não foi possível criar a pasta de gravações.")
		}
	}
	info, err := os.Stat(next)
	if err != nil || !info.IsDir() {
		return errors.New("Escolha uma pasta existente e acessível.")
	}
	probe, err := os.CreateTemp(next, ".estacao-escrita-*")
	if err != nil {
		return errors.New("Sem permissão de escrita na pasta escolhida.")
	}
	closeErr := probe.Close()
	removeErr := os.Remove(probe.Name())
	if closeErr != nil || removeErr != nil {
		return errors.New("Não foi possível validar a escrita na pasta escolhida.")
	}

	if !initial {
		history := append([]string{s.ArchiveDir}, s.PreviousArchiveDirs...)
		var keep []string
		seen := map[string]bool{key: true}
		for _, stored := range history {
			resolved := stationFilePath(stored, configPath)
			if resolved == "" || seen[recordingFolderKey(resolved)] {
				continue
			}
			seen[recordingFolderKey(resolved)] = true
			keep = append(keep, stored)
		}
		s.PreviousArchiveDirs = keep
	}
	s.ArchiveDir = input
	return nil
}
