//go:build windows

package main

import (
	"context"
	"crypto/ed25519"
	"debug/pe"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const updateStartupTimeout = 45 * time.Second

type preparedUpdate struct {
	target, dir, version string
}

type updateCheckResult struct {
	prepared *preparedUpdate
	err      error
}

func updatePaths(exe string) (string, error) {
	info, err := os.Lstat(exe)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("Abra o executável instalado para aplicar a atualização.")
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(exe))
	if err != nil {
		return "", err
	}
	return filepath.Abs(filepath.Join(dir, filepath.Base(exe)))
}

func prepareStationUpdate(ctx context.Context) (_ *preparedUpdate, err error) {
	if updateManifestURL == "" {
		return nil, errors.New("Esta instalação ainda não tem um canal de atualização configurado.")
	}
	key, err := releasePublicKey(updatePublicKey)
	if err != nil {
		return nil, err
	}
	signed, err := checkUpdate(ctx, updateHTTPClient, updateManifestURL, key, appVersion)
	if err != nil || signed == nil {
		return nil, err
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	target, err := updatePaths(exe)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(filepath.Dir(target), updateStagePrefix)
	if err != nil {
		return nil, fmt.Errorf("Não foi possível preparar a atualização na pasta do aplicativo: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dir)
		}
	}()
	next := filepath.Join(dir, "next.exe")
	if err := downloadUpdate(ctx, updateHTTPClient, signed.release, next); err != nil {
		return nil, err
	}
	if err := checkWindowsExecutable(next); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "release.json"), signed.manifest, 0600); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "release.sig"), signed.signature, 0600); err != nil {
		return nil, err
	}
	return &preparedUpdate{target, dir, signed.release.Version}, nil
}

func checkWindowsExecutable(path string) error {
	image, err := pe.Open(path)
	if err != nil {
		return errors.New("A atualização não contém um executável Windows válido.")
	}
	defer image.Close()
	header, ok := image.OptionalHeader.(*pe.OptionalHeader64)
	if !ok || image.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || header.Subsystem != 2 { // Windows GUI
		return errors.New("A atualização não contém um executável Windows x64 compatível.")
	}
	return nil
}

func (p *preparedUpdate) start() error {
	helper := filepath.Join(p.dir, "install.exe")
	if err := copyUpdateExecutable(p.target, helper); err != nil {
		return err
	}
	cmd := exec.Command(helper, "--apply-update", filepath.Base(p.target), strconv.Itoa(os.Getpid()))
	cmd.Dir = filepath.Dir(p.target)
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}

func startUpdateCheck(n *nativeUI) {
	if n.updateResults != nil {
		return
	}
	n.updateResults = make(chan updateCheckResult, 1)
	n.enable(idUpdate, false)
	n.setUpdateButton("Verificando…")
	results := n.updateResults
	ctx := n.c.radio.ctx
	n.updateWorkers.Add(1)
	go func() {
		defer n.updateWorkers.Done()
		prepared, err := prepareStationUpdate(ctx)
		results <- updateCheckResult{prepared, err}
	}()
}

func (n *nativeUI) setUpdateButton(label string) {
	pSetWindowText.Call(n.controls[idUpdate], uintptr(unsafe.Pointer(wstr(label))))
	pInvalidateRect.Call(n.controls[idUpdate], 0, 0)
}

func (n *nativeUI) handleUpdateResult() {
	if n.updateResults == nil || n.settings != nil || n.recovery != nil {
		return
	}
	select {
	case result := <-n.updateResults:
		n.updateResults = nil
		n.enable(idUpdate, true)
		n.setUpdateButton("Verificar atualizações")
		title := "Estação On · versão " + appVersion
		if result.err != nil {
			msgbox(n.hwnd, result.err.Error(), title, 0x30)
			return
		}
		p := result.prepared
		if p == nil {
			msgbox(n.hwnd, "Você já está usando a versão mais recente.", title, 0x40)
			return
		}
		message := "A versão " + p.version + " está pronta. A instalação reinicia o aplicativo e interrompe a transmissão e a gravação por alguns instantes.\n\nInstalar agora?"
		if msgbox(n.hwnd, message, title, 0x124) != 6 {
			_ = os.RemoveAll(p.dir)
			return
		}
		if err := p.start(); err != nil {
			_ = os.RemoveAll(p.dir)
			msgbox(n.hwnd, "Não foi possível iniciar a atualização: "+err.Error(), title, 0x10)
			return
		}
		n.cancel()
	default:
	}
}

func waitUpdateProcess(pid uint32, timeout time.Duration) error {
	h, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, pid)
	if errors.Is(err, syscall.Errno(87)) { // ERROR_INVALID_PARAMETER: process already exited.
		return nil
	}
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(h)
	result, err := syscall.WaitForSingleObject(h, uint32(timeout.Milliseconds()))
	if err != nil {
		return err
	}
	if result != syscall.WAIT_OBJECT_0 {
		return errors.New("O aplicativo não encerrou a tempo.")
	}
	return nil
}

func updatePID(value string) (uint32, error) {
	n, err := strconv.ParseUint(value, 10, 32)
	if err != nil || n == 0 {
		return 0, errors.New("Processo da atualização inválido.")
	}
	return uint32(n), nil
}

func updateStagePath(installDir, name string) (string, error) {
	if !filepath.IsLocal(name) || filepath.Base(name) != name || !strings.HasPrefix(name, updateStagePrefix) {
		return "", errors.New("Pasta temporária da atualização inválida.")
	}
	dir := filepath.Join(installDir, name)
	real, err := filepath.EvalSymlinks(dir)
	if err != nil || !strings.EqualFold(real, dir) {
		return "", errors.New("Pasta temporária da atualização inválida.")
	}
	return dir, nil
}

func verifyStagedUpdate(dir string) error {
	key, err := releasePublicKey(updatePublicKey)
	if err != nil {
		return err
	}
	manifest, err := readUpdateLocalFile(filepath.Join(dir, "release.json"), maxUpdateManifest)
	if err != nil {
		return err
	}
	signature, err := readUpdateLocalFile(filepath.Join(dir, "release.sig"), ed25519.SignatureSize)
	if err != nil {
		return err
	}
	release, newer, err := verifyUpdate(manifest, signature, key, appVersion)
	if err != nil {
		return err
	}
	if !newer {
		return errors.New("O pacote não é mais recente que a versão instalada.")
	}
	f, err := os.Open(filepath.Join(dir, "next.exe"))
	if err != nil {
		return err
	}
	defer f.Close()
	return copyUpdateFile(io.Discard, f, release)
}

func readUpdateLocalFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readLimitedUpdateFile(f, limit)
}

func launchAfterUpdate(target, dir, option string) (*exec.Cmd, error) {
	cmd := exec.Command(target, option, filepath.Base(dir), strconv.Itoa(os.Getpid()))
	cmd.Dir = filepath.Dir(target)
	return cmd, cmd.Start()
}

func updatedAppStarted(cmd *exec.Cmd, dir string) bool {
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	timer := time.NewTimer(updateStartupTimeout)
	defer timer.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-exited:
			return false
		case <-timer.C:
			if cmd.Process.Kill() == nil {
				<-exited
			}
			return false
		case <-tick.C:
			if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
				return true
			}
		}
	}
}

func applyStationUpdate(args []string) error {
	if len(args) != 2 || !filepath.IsLocal(args[0]) || filepath.Base(args[0]) != args[0] ||
		!strings.EqualFold(filepath.Ext(args[0]), ".exe") {
		return errors.New("Executável da atualização inválido.")
	}
	pid, err := updatePID(args[1])
	if err != nil {
		return err
	}
	helper, err := os.Executable()
	if err != nil {
		return err
	}
	installDir := filepath.Dir(filepath.Dir(helper))
	dir, err := updateStagePath(installDir, filepath.Base(filepath.Dir(helper)))
	if err != nil {
		return err
	}
	if err := waitUpdateProcess(pid, updateStartupTimeout); err != nil {
		return err
	}
	target := filepath.Join(installDir, args[0])
	if err := verifyStagedUpdate(dir); err != nil {
		return reopenPreviousStation(target, dir, err)
	}
	originalAvailable, err := replaceUpdateExecutable(target, dir, func() error {
		cmd, err := launchAfterUpdate(target, dir, "--update-ready")
		if err != nil {
			return err
		}
		if !updatedAppStarted(cmd, dir) {
			return errors.New("O aplicativo não confirmou a inicialização.")
		}
		return nil
	})
	if err != nil {
		if originalAvailable {
			return reopenPreviousStation(target, dir, err)
		}
		return err
	}
	return os.WriteFile(filepath.Join(dir, "cleanup"), nil, 0600)
}

func reopenPreviousStation(target, dir string, cause error) error {
	cmd, err := launchAfterUpdate(target, dir, "--update-cleanup")
	if err != nil {
		return fmt.Errorf("%v A versão anterior está em %s: %w", cause, target, err)
	}
	_ = cmd.Process.Release()
	_ = os.WriteFile(filepath.Join(dir, "cleanup"), nil, 0600)
	return cause
}

func finishStationUpdate(args []string) {
	if len(args) != 3 || (args[0] != "--update-ready" && args[0] != "--update-cleanup") {
		return
	}
	pid, err := updatePID(args[2])
	if err != nil {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	dir, err := updateStagePath(filepath.Dir(exe), args[1])
	if err != nil {
		return
	}
	if args[0] == "--update-ready" {
		_ = os.WriteFile(filepath.Join(dir, "ready"), nil, 0600)
	}
	go func() {
		if waitUpdateProcess(pid, 3*time.Minute) == nil {
			if _, err := os.Stat(filepath.Join(dir, "cleanup")); err == nil {
				_ = os.RemoveAll(dir)
			}
		}
	}()
}
