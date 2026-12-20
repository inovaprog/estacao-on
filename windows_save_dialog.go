//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	saveDialogDLL      = syscall.NewLazyDLL("comdlg32.dll")
	pGetSaveFileName   = saveDialogDLL.NewProc("GetSaveFileNameW")
	pCommonDialogError = saveDialogDLL.NewProc("CommDlgExtendedError")
)

type openFilenameW struct {
	size                         uint32
	owner, instance              uintptr
	filter, customFilter         *uint16
	maxCustomFilter, filterIndex uint32
	file                         *uint16
	maxFile                      uint32
	fileTitle                    *uint16
	maxFileTitle                 uint32
	initialDir, title            *uint16
	flags                        uint32
	fileOffset, fileExtension    uint16
	defaultExt                   *uint16
	customData, hook             uintptr
	template                     *uint16
	reserved                     uintptr
	reservedFlags, flagsEx       uint32
}

func chooseArchiveOutput(owner uintptr, initialDir, suggested string) (*archiveOutput, error) {
	buffer := make([]uint16, 32768)
	filter := utf16.Encode([]rune("Áudio MP3 (*.mp3)\x00*.mp3\x00\x00"))
	copy(buffer, utf16.Encode([]rune(suggested)))
	options := openFilenameW{
		size: uint32(unsafe.Sizeof(openFilenameW{})), owner: owner, filter: &filter[0], filterIndex: 1,
		file: &buffer[0], maxFile: uint32(len(buffer)), initialDir: wstr(initialDir),
		title: wstr("Salvar gravação em MP3"), defaultExt: wstr("mp3"),
		flags: 0x00080000 | 0x00000800 | 0x00000008 | 0x00010000, // Explorer, path must exist, keep working dir, no test creation
	}
	ok, _, _ := pGetSaveFileName.Call(uintptr(unsafe.Pointer(&options)))
	runtime.KeepAlive(options)
	if ok == 0 {
		if code, _, _ := pCommonDialogError.Call(); code != 0 {
			return nil, errors.New("Não foi possível abrir a janela para salvar o MP3.")
		}
		return nil, nil
	}
	path := syscall.UTF16ToString(buffer)
	name, err := windowsMP3Name(filepath.Base(path))
	if err != nil {
		return nil, err
	}
	output := &archiveOutput{path: filepath.Join(filepath.Dir(path), name)}
	current, err := os.Lstat(output.path)
	if os.IsNotExist(err) {
		return output, nil
	}
	if err != nil {
		return nil, err
	}
	if !current.Mode().IsRegular() {
		return nil, errors.New("O destino precisa ser um arquivo MP3 comum.")
	}
	if msgbox(owner, "Já existe um arquivo com este nome. Substituir?\n\n"+output.path, "Salvar gravação", 0x124) != 6 {
		return nil, nil
	}
	output.confirmed = current
	return output, nil
}
