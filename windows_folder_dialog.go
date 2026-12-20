//go:build windows

package main

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	folderShell            = syscall.NewLazyDLL("shell32.dll")
	folderOLE              = syscall.NewLazyDLL("ole32.dll")
	pBrowseRecordingFolder = folderShell.NewProc("SHBrowseForFolderW")
	pFolderPathFromItem    = folderShell.NewProc("SHGetPathFromIDListEx")
	pFolderOleInitialize   = folderOLE.NewProc("OleInitialize")
	pFolderOleUninitialize = folderOLE.NewProc("OleUninitialize")
)

type browseFolderW struct {
	owner, root        uintptr
	displayName, title *uint16
	flags              uint32
	callback, data     uintptr
	image              int32
}

func chooseRecordingFolder(owner uintptr) (string, error) {
	result, _, _ := pFolderOleInitialize.Call(0)
	if int32(result) < 0 {
		return "", errors.New("Não foi possível iniciar o seletor de pastas.")
	}
	defer pFolderOleUninitialize.Call()
	var display [260]uint16
	info := browseFolderW{owner: owner, displayName: &display[0],
		title: wstr("Escolher a pasta de gravações do Estação On"), flags: 0x41}
	item, _, _ := pBrowseRecordingFolder.Call(uintptr(unsafe.Pointer(&info)))
	runtime.KeepAlive(info)
	if item == 0 {
		return "", nil
	}
	defer pCoTaskMemFree.Call(item)
	path := make([]uint16, 32768)
	ok, _, _ := pFolderPathFromItem.Call(item, uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)), 0)
	if ok == 0 {
		return "", errors.New("Escolha uma pasta local ou uma pasta compartilhada acessível.")
	}
	return syscall.UTF16ToString(path), nil
}
