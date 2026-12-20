//go:build windows

package main

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

var advapi32 = syscall.NewLazyDLL("advapi32.dll")
var regSetValue = advapi32.NewProc("RegSetValueExW")
var regDeleteValue = advapi32.NewProc("RegDeleteValueW")
var regCreateKey = advapi32.NewProc("RegCreateKeyExW")

func registerAutoStart(enabled bool) error {
	var key syscall.Handle
	subkey, _ := syscall.UTF16PtrFromString(runKey)
	err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, subkey, 0, syscall.KEY_SET_VALUE, &key)
	if err == syscall.ERROR_FILE_NOT_FOUND && enabled {
		r, _, _ := regCreateKey.Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(subkey)), 0, 0, 0, syscall.KEY_SET_VALUE, 0, uintptr(unsafe.Pointer(&key)), 0)
		if r == 0 {
			err = nil
		} else {
			err = syscall.Errno(r)
		}
	}
	if !enabled && err == syscall.ERROR_FILE_NOT_FOUND {
		return nil
	}
	if err != nil {
		return errors.New("Não foi possível acessar a inicialização automática do Windows")
	}
	defer syscall.RegCloseKey(key)
	name, _ := syscall.UTF16PtrFromString("RadioLideranca")
	if !enabled {
		r, _, _ := regDeleteValue.Call(uintptr(key), uintptr(unsafe.Pointer(name)))
		if r == 0 || syscall.Errno(r) == syscall.ERROR_FILE_NOT_FOUND {
			return nil
		}
		return errors.New("Não foi possível remover a inicialização automática do Windows")
	}
	exe, e := os.Executable()
	if e != nil {
		return errors.New("Não foi possível localizar o próprio executável")
	}
	value, e := syscall.UTF16FromString(`"` + exe + `" --autostart`)
	if e != nil {
		return errors.New("Caminho de instalação inválido")
	}
	r, _, _ := regSetValue.Call(uintptr(key), uintptr(unsafe.Pointer(name)), 0, syscall.REG_SZ, uintptr(unsafe.Pointer(&value[0])), uintptr(len(value)*2))
	if r != 0 {
		return errors.New("Não foi possível registrar a inicialização no Windows")
	}
	return nil
}
