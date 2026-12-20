//go:build windows

package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

const (
	setGeneral     = 301
	setStream      = 302
	setArchive     = 303
	setName        = 304
	setSource      = 305
	setGain        = 306
	setLogin       = 307
	setOnOpen      = 308
	setTheme       = 309
	setURL         = 310
	setFFmpeg      = 311
	setShow        = 312
	setFolder      = 313
	setSave        = 314
	setClose       = 315
	setScan        = 316
	setImport      = 317
	setBAT         = 318
	setBrowse      = 319
	wmSettingsScan = 0x8010
)

type stationSettingsDialog struct {
	n               *nativeUI
	hwnd            uintptr
	controls        map[int]uintptr
	tab             int
	status          string
	err             bool
	scanning        bool
	scanResult      chan []Device
	verifiedFFmpeg  string
	verifiedSources []Device
}

var stationSettingsGroups = [][]int{{setName, setSource, setGain, setLogin, setOnOpen, setTheme, setScan}, {setURL, setFFmpeg, setShow, setBAT, setImport}, {setFolder, setBrowse}}

func (d *stationSettingsDialog) control(id int, class, text string, style, ex uintptr, x, y, w, h int) uintptr {
	n := d.n
	hwnd, _, _ := pCreateWindow.Call(ex, uintptr(unsafe.Pointer(wstr(class))), uintptr(unsafe.Pointer(wstr(text))), wsChild|wsVisible|wsTabstop|style, uintptr(n.scale(x)), uintptr(n.scale(y)), uintptr(n.scale(w)), uintptr(n.scale(h)), d.hwnd, uintptr(id), n.instance, 0)
	d.controls[id] = hwnd
	send(hwnd, wmSetFont, n.font, 1)
	return hwnd
}
func (d *stationSettingsDialog) set(id int, value string) {
	pSetWindowText.Call(d.controls[id], uintptr(unsafe.Pointer(wstr(value))))
}
func (d *stationSettingsDialog) get(id int) string {
	h := d.controls[id]
	l, _, _ := pGetWindowTextLength.Call(h)
	if l > 32767 {
		return ""
	}
	buf := make([]uint16, l+1)
	pGetWindowText.Call(h, uintptr(unsafe.Pointer(&buf[0])), l+1)
	return syscall.UTF16ToString(buf)
}
func (d *stationSettingsDialog) edit(id int, value string, x, y, w int, masked bool) {
	style := uintptr(0x0080)
	if masked {
		style |= 0x0020
	}
	d.control(id, "EDIT", value, style, 0x200, x, y, w, 33)
}
func (d *stationSettingsDialog) button(id int, label string, x, y, w, h int) {
	d.control(id, "BUTTON", label, bsOwnerDraw, 0, x, y, w, h)
}
func (d *stationSettingsDialog) check(id int, label string, on bool, x, y, w int) {
	h := d.control(id, "BUTTON", label, 3, 0, x, y, w, 31)
	if on {
		send(h, bmSetCheck, 1, 0)
	}
}
func (d *stationSettingsDialog) checked(id int) bool {
	return send(d.controls[id], bmGetCheck, 0, 0) == 1
}
func (d *stationSettingsDialog) changeTab(tab int) {
	d.tab = tab
	for i, ids := range stationSettingsGroups {
		for _, id := range ids {
			v := uintptr(0)
			if i == tab {
				v = 5
			}
			pShowWindow.Call(d.controls[id], v)
		}
	}
	for _, id := range []int{setGeneral, setStream, setArchive} {
		pInvalidateRect.Call(d.controls[id], 0, 0)
	}
	pInvalidateRect.Call(d.hwnd, 0, 0)
}
func (d *stationSettingsDialog) feedback(msg string, err bool) {
	d.status, d.err = msg, err
	pInvalidateRect.Call(d.hwnd, 0, 0)
}
func (d *stationSettingsDialog) scan() {
	if d.scanning {
		return
	}
	d.scanning = true
	pEnableWindow.Call(d.controls[setScan], 0)
	d.feedback("Consultando entradas de áudio disponíveis...", false)
	_, path := d.n.c.stationSnapshot()
	f := findFFmpeg(stationFilePath(strings.TrimSpace(d.get(setFFmpeg)), path))
	if f == "" {
		d.scanning = false
		pEnableWindow.Call(d.controls[setScan], 1)
		d.feedback("FFmpeg não encontrado. Confira o caminho em Transmissão.", true)
		return
	}
	device := strings.TrimPrefix(strings.TrimSpace(d.get(setSource)), "dshow:audio=")
	if d.n.firstSetup {
		device = ""
	}
	d.verifiedFFmpeg = f
	h := d.hwnd
	ch := d.scanResult
	go func() { ch <- devicesFor(f, device); pPostMessage.Call(h, wmSettingsScan, 0, 0) }()
}
func (d *stationSettingsDialog) finishScan() {
	select {
	case devices := <-d.scanResult:
		d.verifiedSources = devices
		old := d.get(setSource)
		h := d.controls[setSource]
		send(h, cbResetContent, 0, 0)
		for _, device := range devices {
			if device.Driver == "dshow" {
				p := wstr(device.Name)
				send(h, cbAddString, 0, uintptr(unsafe.Pointer(p)))
				runtime.KeepAlive(p)
			}
		}
		d.set(setSource, old)
		d.scanning = false
		pEnableWindow.Call(d.controls[setScan], 1)
		if d.n.firstSetup && !slices.ContainsFunc(devices, func(device Device) bool { return device.Driver == "dshow" }) {
			d.feedback("Nenhuma entrada de áudio encontrada. Confira o dispositivo e o FFmpeg.", true)
		} else {
			d.feedback("Escolha a entrada de áudio na lista.", false)
		}
	default:
	}
}
func (d *stationSettingsDialog) importBAT() {
	path := strings.Trim(strings.TrimSpace(d.get(setBAT)), "\"")
	data, e := os.ReadFile(path)
	if e != nil {
		d.feedback("Não foi possível ler o BAT antigo. Informe o caminho completo.", true)
		return
	}
	text := string(data)
	dest := batDestination.FindString(text)
	if !validDestination(dest) {
		d.feedback("O BAT não contém um endereço Icecast válido.", true)
		return
	}
	d.set(setURL, dest)
	if m := batAudio.FindStringSubmatch(text); len(m) > 1 {
		d.set(setSource, m[1])
	}
	if m := batFFmpeg.FindStringSubmatch(text); len(m) > 1 {
		d.set(setFFmpeg, m[1])
	}
	d.feedback("Parâmetros do BAT carregados. Revise e salve as configurações.", false)
}
func (d *stationSettingsDialog) save() {
	s, path := d.n.c.stationSnapshot()
	s.StationName = strings.TrimSpace(d.get(setName))
	s.DeviceID = "dshow:audio=" + strings.TrimPrefix(strings.TrimSpace(d.get(setSource)), "dshow:audio=")
	s.Destination = strings.TrimSpace(d.get(setURL))
	s.FFmpegPath = strings.TrimSpace(d.get(setFFmpeg))
	g, e := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(d.get(setGain)), ",", "."), 64)
	if e != nil {
		d.changeTab(0)
		d.feedback("Informe um ganho válido entre -30 e +18 dB.", true)
		return
	}
	s.Gain = g
	s.AutoStart = d.checked(setLogin)
	s.AutoTransmit = d.checked(setOnOpen)
	if send(d.controls[setTheme], cbGetCurSel, 0, 0) == 1 {
		s.Theme = "dark"
	} else {
		s.Theme = "light"
	}
	s.MigrateLegacy = false
	if e = s.validate(); e != nil {
		d.feedback(e.Error(), true)
		return
	}
	f := findFFmpeg(stationFilePath(s.FFmpegPath, path))
	if f == "" {
		d.changeTab(1)
		d.feedback("FFmpeg não encontrado. Confira o caminho antes de salvar.", true)
		return
	}
	if d.n.firstSetup && (d.scanning || d.verifiedFFmpeg != f || !slices.ContainsFunc(d.verifiedSources, func(device Device) bool { return device.ID == s.DeviceID && device.Driver == "dshow" })) {
		d.changeTab(0)
		d.feedback("Clique em Listar entradas e selecione uma fonte de áudio verificada.", true)
		return
	}
	if e = s.configureRecordingFolder(d.get(setFolder), path, d.n.firstSetup); e != nil {
		d.changeTab(2)
		d.feedback(e.Error(), true)
		return
	}
	if e = d.n.c.saveStation(s); e != nil {
		d.feedback(e.Error(), true)
		return
	}
	n := d.n
	if !n.setupOnly {
		n.applyTheme(s.Theme == "dark", false)
		msgbox(d.hwnd, "Configurações salvas em station.json. As alterações técnicas serão aplicadas quando você reabrir o Estação. A sessão atual continua ativa.", "Estação", 0x40)
	} else if n.firstSetup {
		msgbox(d.hwnd, "Configuração salva. Abra Estacao.exe para iniciar o aplicativo.", "Estação", 0x40)
	} else {
		msgbox(d.hwnd, "Configuração salva. O aplicativo anterior não foi interrompido. Feche-o antes de abrir o Estação.", "Estação", 0x40)
	}
	pDestroyWindow.Call(d.hwnd)
}
func (d *stationSettingsDialog) paint() {
	var ps winPaint
	dc, _, _ := pBeginPaint.Call(d.hwnd, uintptr(unsafe.Pointer(&ps)))
	defer pEndPaint.Call(d.hwnd, uintptr(unsafe.Pointer(&ps)))
	if dc == 0 {
		return
	}
	n := d.n
	n.fill(dc, 0, 0, 656, 490, bg)
	n.label(dc, "Configurações", 22, 17, 612, 35, n.title, ink, 0)
	sub := "Alterações técnicas serão aplicadas ao reabrir."
	if n.setupOnly {
		sub = "Modo de configuração · não captura nem transmite áudio"
	}
	n.label(dc, sub, 23, 51, 610, 23, n.small, secondary, 0)
	n.round(dc, uiRect{22, 119, 612, 281}, 10, panel, line)
	switch d.tab {
	case 0:
		n.label(dc, "Nome da rádio", 39, 132, 570, 19, n.small, secondary, 0)
		n.label(dc, "Fonte de áudio (DirectShow)", 39, 192, 570, 19, n.small, secondary, 0)
		n.label(dc, "Ganho (dB)", 39, 256, 108, 20, n.small, secondary, 0)
		n.label(dc, "Aparência", 200, 256, 150, 20, n.small, secondary, 0)
	case 1:
		n.label(dc, "Destino Icecast", 39, 132, 570, 19, n.small, secondary, 0)
		n.label(dc, "Caminho do FFmpeg", 39, 219, 570, 19, n.small, secondary, 0)
		n.label(dc, "Importar o BAT antigo (caminho completo, opcional)", 39, 288, 570, 19, n.small, secondary, 0)
		n.label(dc, "MP3 · 128 kbps · 44,1 kHz · Estéreo (preservado)", 39, 363, 570, 20, n.small, secondary, 0)
	case 2:
		n.label(dc, "Pasta das gravações", 39, 132, 570, 19, n.small, secondary, 0)
		n.label(dc, "Retenção", 39, 202, 100, 23, n.bold, ink, 0)
		n.label(dc, "30 dias · aproximadamente 41,5 GB", 39, 231, 570, 22, n.font, secondary, 0)
		n.label(dc, "A nova pasta será usada ao reabrir. Os arquivos das pastas anteriores continuam disponíveis para resgate.", 39, 282, 566, 52, n.small, secondary, 0x10)
	}
	color := secondary
	if d.err {
		color = red
	}
	n.label(dc, d.status, 22, 410, 612, 34, n.small, color, 0x10)
}
func (d *stationSettingsDialog) drawButton(di *winDrawItem) {
	n := d.n
	r := di.Rect
	id := int(di.CtlID)
	fill, stroke, fg := panel, line, ink
	pFillRect.Call(di.Hdc, uintptr(unsafe.Pointer(&r)), n.brush(bg))
	if id == setSave {
		fill, stroke, fg = green, noBorder, accentText
	}
	if id == setGeneral+d.tab {
		fill, stroke, fg = greenSoft, green, green
	}
	if di.ItemState&4 != 0 {
		fill, stroke, fg = trackBg, line, secondary
	} else if di.ItemState&1 != 0 {
		fill = trackBg
	}
	n.roundPx(di.Hdc, r, 7, fill, stroke)
	old, _, _ := pSelectObject.Call(di.Hdc, n.font)
	pSetBkMode.Call(di.Hdc, 1)
	pSetTextColor.Call(di.Hdc, fg)
	label := wstr(d.get(id))
	pDrawText.Call(di.Hdc, uintptr(unsafe.Pointer(label)), ^uintptr(0), uintptr(unsafe.Pointer(&r)), 0x0825)
	runtime.KeepAlive(label)
	pSelectObject.Call(di.Hdc, old)
	if di.ItemState&0x10 != 0 && di.ItemState&4 == 0 {
		r.Left += 4
		r.Top += 4
		r.Right -= 4
		r.Bottom -= 4
		pDrawFocusRect.Call(di.Hdc, uintptr(unsafe.Pointer(&r)))
	}
}
func stationSettingsProc(hwnd uintptr, m uint32, w, l uintptr) uintptr {
	n := desktop
	if n != nil && n.settings != nil && n.settings.hwnd == hwnd {
		d := n.settings
		switch m {
		case wmEraseBg:
			return 1
		case wmPaint:
			d.paint()
			return 0
		case wmDrawItem:
			if l != 0 {
				di := (*winDrawItem)(unsafe.Pointer(l))
				if di.CtlType == 4 {
					d.drawButton(di)
					return 1
				}
			}
		case wmCtlColorStatic, 0x0133, 0x0134: // edit/list/static colors
			pSetBkColor.Call(w, panel)
			pSetTextColor.Call(w, ink)
			return n.brush(panel)
		case wmSettingsScan:
			d.finishScan()
			return 0
		case wmCommand:
			id, code := int(w&0xffff), int(w>>16&0xffff)
			if code != 0 {
				break
			}
			switch id {
			case setGeneral, setStream, setArchive:
				d.changeTab(id - setGeneral)
			case setClose, 2:
				pDestroyWindow.Call(hwnd)
			case setSave, 1:
				d.save()
			case setScan:
				d.scan()
			case setImport:
				d.importBAT()
			case setBrowse:
				folder, err := chooseRecordingFolder(hwnd)
				if err != nil {
					d.feedback(err.Error(), true)
				} else if folder != "" {
					d.set(setFolder, folder)
					d.feedback("Salve e reabra o Estação On para gravar na nova pasta.", false)
				}
			case setShow:
				ch := uintptr('*')
				if d.checked(setShow) {
					ch = 0
				}
				send(d.controls[setURL], 0x00cc, ch, 0)
				pInvalidateRect.Call(d.controls[setURL], 0, 0)
			}
			return 0
		case wmClose:
			pDestroyWindow.Call(hwnd)
			return 0
		case wmDestroy:
			n.settings = nil
			if n.setupOnly {
				pPostQuitMessage.Call(0)
			} else {
				pEnableWindow.Call(n.hwnd, 1)
				pSetForeground.Call(n.hwnd)
			}
			return 0
		}
	}
	v, _, _ := pDefWindowProc.Call(hwnd, uintptr(m), w, l)
	return v
}
func (n *nativeUI) openStationSettings() {
	if n.settings != nil {
		pSetForeground.Call(n.settings.hwnd)
		return
	}
	name := wstr("EstacaoConfigWindow")
	if !n.settingsClass {
		cursor, _, _ := pLoadCursor.Call(0, 32512)
		largeIcon, smallIcon := stationWindowIcons(n.instance)
		wc := winClass{Size: uint32(unsafe.Sizeof(winClass{})), Style: 3, WndProc: syscall.NewCallback(stationSettingsProc), Instance: n.instance, Icon: largeIcon, IconSm: smallIcon, Cursor: cursor, ClassName: uintptr(unsafe.Pointer(name))}
		ok, _, _ := pRegisterClass.Call(uintptr(unsafe.Pointer(&wc)))
		runtime.KeepAlive(name)
		if ok == 0 {
			n.fail(errors.New("Não foi possível abrir as configurações."))
			return
		}
		n.settingsClass = true
	}
	const style = 0x00c80000 | wsClipChildren
	const ex = 0x00010000
	outer := n.rect(0, 0, 656, 490)
	pAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&outer)), style, 0, ex)
	ww, hh := outer.Right-outer.Left, outer.Bottom-outer.Top
	var work, owner winRect
	pSystemParametersInfo.Call(0x0030, 0, uintptr(unsafe.Pointer(&work)), 0)
	if n.hwnd != 0 {
		pGetWindowRect.Call(n.hwnd, uintptr(unsafe.Pointer(&owner)))
	} else {
		owner = work
	}
	x, y := owner.Left+(owner.Right-owner.Left-ww)/2, owner.Top+(owner.Bottom-owner.Top-hh)/2
	if x+ww > work.Right {
		x = work.Right - ww
	}
	if y+hh > work.Bottom {
		y = work.Bottom - hh
	}
	if x < work.Left {
		x = work.Left
	}
	if y < work.Top {
		y = work.Top
	}
	hwnd, _, _ := pCreateWindow.Call(ex, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(wstr("Estação — Configurações"))), style, uintptr(x), uintptr(y), uintptr(ww), uintptr(hh), n.hwnd, 0, n.instance, 0)
	runtime.KeepAlive(name)
	if hwnd == 0 {
		n.fail(errors.New("Não foi possível criar a janela de configurações."))
		return
	}
	d := &stationSettingsDialog{n: n, hwnd: hwnd, controls: map[int]uintptr{}, scanResult: make(chan []Device, 1)}
	n.settings = d
	s, _ := n.c.stationSnapshot()
	d.button(setGeneral, "Geral", 22, 82, 135, 31)
	d.button(setStream, "Transmissão", 167, 82, 135, 31)
	d.button(setArchive, "Gravações", 312, 82, 135, 31)
	d.edit(setName, s.StationName, 39, 154, 578, false)
	source := strings.TrimPrefix(s.DeviceID, "dshow:audio=")
	d.control(setSource, "COMBOBOX", "", 0x0002|0x00200000, 0, 39, 214, 445, 190)
	d.set(setSource, source)
	d.button(setScan, "Listar entradas", 493, 214, 124, 32)
	d.edit(setGain, fmt.Sprintf("%.1f", s.Gain), 39, 278, 130, false)
	hTheme := d.control(setTheme, "COMBOBOX", "", 0x0003, 0, 200, 278, 170, 125)
	for _, label := range []string{"Claro", "Escuro"} {
		p := wstr(label)
		send(hTheme, cbAddString, 0, uintptr(unsafe.Pointer(p)))
		runtime.KeepAlive(p)
	}
	t := uintptr(0)
	if s.Theme == "dark" {
		t = 1
	}
	send(hTheme, cbSetCurSel, t, 0)
	d.check(setLogin, "Iniciar com o Windows", s.AutoStart, 39, 328, 285)
	d.check(setOnOpen, "Transmitir ao abrir", s.AutoTransmit, 39, 359, 285)
	d.edit(setURL, s.Destination, 39, 154, 578, true)
	d.check(setShow, "Mostrar destino", false, 39, 187, 260)
	d.edit(setFFmpeg, s.FFmpegPath, 39, 241, 578, false)
	d.edit(setBAT, "", 39, 310, 449, false)
	d.button(setImport, "Importar BAT", 497, 310, 120, 33)
	d.edit(setFolder, s.ArchiveDir, 39, 154, 447, false)
	d.button(setBrowse, "Escolher pasta", 493, 154, 124, 32)
	d.button(setClose, "Cancelar", 350, 449, 113, 34)
	d.button(setSave, "Salvar configurações", 473, 449, 161, 34)
	for _, h := range d.controls {
		if h == 0 {
			pDestroyWindow.Call(hwnd)
			n.fail(errors.New("Não foi possível criar um controle de configuração."))
			return
		}
	}
	d.changeTab(0)
	d.feedback("Formato de áudio preservado: MP3 128 kbps, 44,1 kHz, estéreo.", false)
	if n.firstSetup {
		d.feedback("Primeira instalação. Preencha o destino Icecast e escolha uma entrada de áudio.", false)
	}
	if !n.setupOnly {
		pEnableWindow.Call(n.hwnd, 0)
	}
	pShowWindow.Call(hwnd, 5)
	pSetForeground.Call(hwnd)
	pSetFocus.Call(d.controls[setName])
}
func runStationSetup(c *Controller, first bool) {
	pSetDPIAware.Call()
	instance, _, _ := pGetModule.Call(0)
	n := &nativeUI{c: c, instance: instance, dpi: 1, setupOnly: true, firstSetup: first, brushes: map[uintptr]uintptr{}, pens: map[uintptr]uintptr{}, controls: map[int]uintptr{}, enabled: map[int]bool{}, visible: map[int]bool{}}
	var work winRect
	if ok, _, _ := pSystemParametersInfo.Call(0x0030, 0, uintptr(unsafe.Pointer(&work)), 0); ok != 0 {
		n.dpi = math.Min(1, math.Min(float64(work.Right-work.Left)/690, float64(work.Bottom-work.Top)/535))
		if n.dpi < .7 {
			n.dpi = .7
		}
	}
	s, _ := c.stationSnapshot()
	n.dark = s.Theme == "dark"
	palette(n.dark)
	n.font = n.fontOf(15, 400, "Segoe UI")
	n.small = n.fontOf(13, 400, "Segoe UI")
	n.bold = n.fontOf(19, 600, "Segoe UI")
	n.title = n.fontOf(27, 700, "Segoe UI")
	n.mono = n.fontOf(14, 600, "Consolas")
	desktop = n
	defer func() {
		desktop = nil
		for _, v := range n.brushes {
			pDeleteObject.Call(v)
		}
		for _, v := range n.pens {
			pDeleteObject.Call(v)
		}
		for _, v := range []uintptr{n.font, n.small, n.bold, n.title, n.mono} {
			pDeleteObject.Call(v)
		}
	}()
	n.openStationSettings()
	if n.settings == nil {
		return
	}
	var m winMsg
	for {
		v, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(v) <= 0 {
			break
		}
		if n.settings != nil {
			if v, _, _ := pIsDialogMessage.Call(n.settings.hwnd, uintptr(unsafe.Pointer(&m))); v != 0 {
				continue
			}
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}
