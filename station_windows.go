//go:build windows

package main

import (
	"context"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"unsafe"
)

func runStationWindows() {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "--apply-update" {
		if err := applyStationUpdate(args[1:]); err != nil {
			showAppError(err.Error())
		}
		return
	}
	setup := false
	for _, arg := range args {
		if arg == "--setup" {
			setup = true
		}
	}
	// Setup can coexist with V5/V6, yet cannot race with another Estacao
	// instance writing the same configuration.
	h, _, e := pCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(wstr(`Local\Estacao-Configuracao`))))
	if h == 0 || e == syscall.Errno(183) {
		if h != 0 {
			pCloseHandle.Call(h)
		}
		showAppError("O Estação já está aberto. Use a janela existente.")
		return
	}
	defer pCloseHandle.Call(h)
	path := stationPath()
	if !setup {
		release, e := acquireInstance() // shared with V5/V6
		if e != nil {
			showAppError(e.Error())
			return
		}
		defer release()
	}
	cfg, fresh, e := stationForLaunch(path, preferencePath(), loadBat)
	if e != nil {
		showAppError(e.Error())
		return
	}
	f := findFFmpeg(stationFilePath(cfg.FFmpegPath, path))
	c := newController(f, cfg.Destination, strings.TrimPrefix(cfg.DeviceID, "dshow:audio="))
	c.bindStation(path, cfg)
	if setup || fresh {
		runStationSetup(c, fresh)
		return
	}
	if f == "" {
		showAppError("FFmpeg não encontrado. Verifique station.json ou execute Configurar.cmd.")
		return
	}
	// Take over the existing login entry only after the old application has
	// released its mutex and the new configuration was validated.
	if e = registerAutoStart(cfg.AutoStart); e != nil {
		showAppError(e.Error())
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	c.radio = newRadioEngine(c, stationFilePath(cfg.ArchiveDir, path), cfg.previousRecordingRoots(path)...)
	c.radio.start(ctx)
	runWindowsDesktop(c, ctx, cancel)
	cancel()
	c.radio.wait()
}
