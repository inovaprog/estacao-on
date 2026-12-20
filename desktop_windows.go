//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32                  = syscall.NewLazyDLL("user32.dll")
	gdi32                   = syscall.NewLazyDLL("gdi32.dll")
	kernel32                = syscall.NewLazyDLL("kernel32.dll")
	comctl32                = syscall.NewLazyDLL("comctl32.dll")
	pRegisterClass          = user32.NewProc("RegisterClassExW")
	pCreateWindow           = user32.NewProc("CreateWindowExW")
	pDefWindowProc          = user32.NewProc("DefWindowProcW")
	pShowWindow             = user32.NewProc("ShowWindow")
	pUpdateWindow           = user32.NewProc("UpdateWindow")
	pGetMessage             = user32.NewProc("GetMessageW")
	pTranslateMessage       = user32.NewProc("TranslateMessage")
	pDispatchMessage        = user32.NewProc("DispatchMessageW")
	pPostQuitMessage        = user32.NewProc("PostQuitMessage")
	pPostMessage            = user32.NewProc("PostMessageW")
	pDestroyWindow          = user32.NewProc("DestroyWindow")
	pGetClientRect          = user32.NewProc("GetClientRect")
	pMoveWindow             = user32.NewProc("MoveWindow")
	pSendMessage            = user32.NewProc("SendMessageW")
	pEnableWindow           = user32.NewProc("EnableWindow")
	pSetWindowText          = user32.NewProc("SetWindowTextW")
	pGetWindowText          = user32.NewProc("GetWindowTextW")
	pGetWindowTextLength    = user32.NewProc("GetWindowTextLengthW")
	pSetTimer               = user32.NewProc("SetTimer")
	pKillTimer              = user32.NewProc("KillTimer")
	pInvalidateRect         = user32.NewProc("InvalidateRect")
	pBeginPaint             = user32.NewProc("BeginPaint")
	pEndPaint               = user32.NewProc("EndPaint")
	pFillRect               = user32.NewProc("FillRect")
	pDrawText               = user32.NewProc("DrawTextW")
	pDrawFocusRect          = user32.NewProc("DrawFocusRect")
	pMessageBox             = user32.NewProc("MessageBoxW")
	pLoadCursor             = user32.NewProc("LoadCursorW")
	pLoadImage              = user32.NewProc("LoadImageW")
	pGetSystemMetrics       = user32.NewProc("GetSystemMetrics")
	pSetDPIAware            = user32.NewProc("SetProcessDPIAware")
	pGetDPIForWindow        = user32.NewProc("GetDpiForWindow")
	pSetWindowPos           = user32.NewProc("SetWindowPos")
	pSystemParametersInfo   = user32.NewProc("SystemParametersInfoW")
	pGetModule              = kernel32.NewProc("GetModuleHandleW")
	pDiskSpace              = kernel32.NewProc("GetDiskFreeSpaceExW")
	pCreateMutex            = kernel32.NewProc("CreateMutexW")
	pCloseHandle            = kernel32.NewProc("CloseHandle")
	pInitCommonControls     = comctl32.NewProc("InitCommonControlsEx")
	pCreateBrush            = gdi32.NewProc("CreateSolidBrush")
	pCreatePen              = gdi32.NewProc("CreatePen")
	pRoundRect              = gdi32.NewProc("RoundRect")
	pSelectClipRgn          = gdi32.NewProc("SelectClipRgn")
	pIntersectClipRect      = gdi32.NewProc("IntersectClipRect")
	pGetStockObject         = gdi32.NewProc("GetStockObject")
	pDeleteObject           = gdi32.NewProc("DeleteObject")
	pCreateFont             = gdi32.NewProc("CreateFontW")
	pSelectObject           = gdi32.NewProc("SelectObject")
	pSetTextColor           = gdi32.NewProc("SetTextColor")
	pSetBkMode              = gdi32.NewProc("SetBkMode")
	pSetBkColor             = gdi32.NewProc("SetBkColor")
	pCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	pCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	pDeleteDC               = gdi32.NewProc("DeleteDC")
	pBitBlt                 = gdi32.NewProc("BitBlt")
)

const (
	wmDestroy          = 0x0002
	wmSize             = 0x0005
	wmPaint            = 0x000f
	wmClose            = 0x0010
	wmEraseBg          = 0x0014
	wmGetMinMax        = 0x0024
	wmDrawItem         = 0x002b
	wmNotify           = 0x004e
	wmCommand          = 0x0111
	wmHScroll          = 0x0114
	wmTimer            = 0x0113
	wmCtlColorStatic   = 0x0138
	wmAppRefresh       = 0x8001
	wmAppClose         = 0x8002
	wsClipChildren     = 0x02000000
	wsClipSiblings     = 0x04000000
	wsChild            = 0x40000000
	wsVisible          = 0x10000000
	wsTabstop          = 0x00010000
	wsOverlappedWindow = 0x00cf0000
	cbAddString        = 0x0143
	cbGetCurSel        = 0x0147
	cbSetCurSel        = 0x014e
	cbResetContent     = 0x014b
	bmGetCheck         = 0x00f0
	bmSetCheck         = 0x00f1
	tbmGetPos          = 0x0400
	tbmSetPos          = 0x0405
	tbmSetRange        = 0x0406
	tbmGetThumbRect    = 0x0419
	tbmGetChannelRect  = 0x041a
	cbSetItemHeight    = 0x0153
	bsOwnerDraw        = 0x000b
	wmSetFont          = 0x0030
	idCombo            = 101
	idRefresh          = 102
	idStream           = 104
	idStop             = 105
	idAuto             = 106
	idGain             = 107
	idReset            = 108
	idRecover          = 109
	idSettings         = 110
	idTheme            = 111
	idMinus            = 112
	idPlus             = 113
	idUpdate           = 114
)

type winRect struct{ Left, Top, Right, Bottom int32 }
type winPoint struct{ X, Y int32 }
type winMsg struct {
	Hwnd           uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	Pt             winPoint
	Private        uint32
}
type winPaint struct {
	Hdc                uintptr
	Erase              int32
	Rect               winRect
	Restore, IncUpdate int32
	Reserved           [32]byte
}
type winClass struct {
	Size                                                            uint32
	Style                                                           uint32
	WndProc                                                         uintptr
	ClsExtra, WndExtra                                              int32
	Instance, Icon, Cursor, Background, MenuName, ClassName, IconSm uintptr
}

// Load the embedded, multi-resolution Windows icon once per application.
// Handles remain alive for the registered window classes until process exit.
const stationIconResource = 101

var stationIconLarge, stationIconSmall uintptr

func stationWindowIcons(instance uintptr) (uintptr, uintptr) {
	if stationIconLarge == 0 {
		w, _, _ := pGetSystemMetrics.Call(11) // SM_CXICON
		h, _, _ := pGetSystemMetrics.Call(12) // SM_CYICON
		stationIconLarge, _, _ = pLoadImage.Call(instance, stationIconResource, 1, w, h, 0)
	}
	if stationIconSmall == 0 {
		w, _, _ := pGetSystemMetrics.Call(49) // SM_CXSMICON
		h, _, _ := pGetSystemMetrics.Call(50) // SM_CYSMICON
		stationIconSmall, _, _ = pLoadImage.Call(instance, stationIconResource, 1, w, h, 0)
	}
	if stationIconSmall == 0 {
		stationIconSmall = stationIconLarge
	}
	return stationIconLarge, stationIconSmall
}

type winMinMax struct{ Reserved, MaxSize, MaxPosition, MinTrackSize, MaxTrackSize winPoint }
type winDrawItem struct {
	CtlType, CtlID, ItemID, ItemAction, ItemState uint32
	HwndItem, Hdc                                 uintptr
	Rect                                          winRect
	ItemData                                      uintptr
}
type winNMHeader struct {
	HwndFrom, IDFrom uintptr
	Code             int32
}
type winCustomDraw struct {
	Header    winNMHeader
	Stage     uint32
	Hdc       uintptr
	Rect      winRect
	ItemSpec  uintptr
	ItemState uint32
	ItemParam uintptr
}
type nativeUI struct {
	c                              *Controller
	cancel                         context.CancelFunc
	hwnd, instance                 uintptr
	dpi                            float64
	controls                       map[int]uintptr
	font, small, bold, title, mono uintptr
	geometry                       desktopLayout
	enabled, visible               map[int]bool
	brushes                        map[uintptr]uintptr
	pens                           map[uintptr]uintptr
	clipVisible                    bool
	bufferDC, bufferBMP, bufferOld uintptr
	bufferW, bufferH               int32
	devices                        []Device
	refreshing                     bool
	peak                           [2]float64
	peakUntil                      [2]time.Time
	clipUntil                      time.Time
	lastStatus                     Status
	recovery                       *recoverDialog
	recoverClass                   bool
	settings                       *stationSettingsDialog
	settingsClass                  bool
	setupOnly                      bool
	firstSetup                     bool
	connectedAt                    time.Time
	lastClock                      time.Time
	recordingDisplay               recordingPanel
	recordingStarted               time.Time
	disk                           recordingDisk
	diskChan                       chan recordingDisk
	diskAt                         time.Time
	diskPending                    bool
	dark                           bool
	updateResults                  chan updateCheckResult
	updateWorkers                  sync.WaitGroup
}

var desktop *nativeUI

func wstr(s string) *uint16      { p, _ := syscall.UTF16PtrFromString(s); return p }
func rgb(r, g, b uint32) uintptr { return uintptr(r | g<<8 | b<<16) }

var (
	bg          = rgb(238, 241, 244)
	panel       = rgb(255, 255, 255)
	ink         = rgb(19, 38, 45)
	secondary   = rgb(90, 108, 119)
	line        = rgb(222, 230, 232)
	green       = rgb(23, 102, 87)
	greenBright = rgb(85, 213, 164)
	greenSoft   = rgb(218, 244, 231)
	yellow      = rgb(245, 183, 73)
	red         = rgb(185, 40, 52)
	redSoft     = rgb(253, 234, 231)
	trackBg     = rgb(226, 233, 236)
	darkMeter   = rgb(19, 35, 42)
	darkSegment = rgb(43, 63, 70)
	meterText   = rgb(232, 245, 242)
	meterMuted  = rgb(159, 180, 184)
)

var accentText = rgb(255, 255, 255)

func palette(dark bool) {
	if dark {
		bg = rgb(24, 32, 36)
		panel = rgb(38, 50, 56)
		ink = rgb(241, 245, 245)
		secondary = rgb(175, 190, 197)
		line = rgb(58, 71, 78)
		green = rgb(99, 214, 174)
		greenSoft = rgb(40, 69, 59)
		red = rgb(243, 155, 159)
		redSoft = rgb(69, 46, 50)
		trackBg = rgb(58, 71, 78)
		accentText = rgb(16, 45, 34)
	} else {
		bg = rgb(238, 241, 244)
		panel = rgb(255, 255, 255)
		ink = rgb(24, 38, 45)
		secondary = rgb(90, 104, 114)
		line = rgb(224, 229, 233)
		green = rgb(23, 102, 87)
		greenSoft = rgb(231, 244, 237)
		red = rgb(185, 40, 52)
		redSoft = rgb(251, 237, 238)
		trackBg = rgb(226, 233, 236)
		accentText = rgb(255, 255, 255)
	}
}

const noBorder = ^uintptr(0)

func msgbox(hwnd uintptr, text, title string, flags uintptr) uintptr {
	r, _, _ := pMessageBox.Call(hwnd, uintptr(unsafe.Pointer(wstr(text))), uintptr(unsafe.Pointer(wstr(title))), flags)
	return r
}
func showAppError(s string) { msgbox(0, s, "Estação", 0x10) }
func acquireInstance() (func(), error) {
	h, _, e := pCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(wstr(`Local\RadioLideranca-Transmissor`))))
	if h == 0 {
		return func() {}, errors.New("Não foi possível inicializar o aplicativo")
	}
	if e == syscall.Errno(183) {
		pCloseHandle.Call(h)
		return func() {}, errors.New("A versão anterior ou outra instância está aberta. Feche-a antes de transmitir.")
	}
	return func() { pCloseHandle.Call(h) }, nil
}
func (n *nativeUI) scale(v int) int { return int(math.Round(float64(v) * n.dpi)) }
func (n *nativeUI) rect(x, y, w, h int) winRect {
	return winRect{int32(n.scale(x)), int32(n.scale(y)), int32(n.scale(x + w)), int32(n.scale(y + h))}
}
func (n *nativeUI) fontOf(size, weight int, face string) uintptr {
	h, _, _ := pCreateFont.Call(uintptr(int32(-n.scale(size))), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wstr(face))))
	return h
}
func send(h uintptr, m uint32, w, l uintptr) uintptr {
	r, _, _ := pSendMessage.Call(h, uintptr(m), w, l)
	return r
}
func (n *nativeUI) control(id int, class, label string, style uintptr) uintptr {
	h, _, _ := pCreateWindow.Call(0, uintptr(unsafe.Pointer(wstr(class))), uintptr(unsafe.Pointer(wstr(label))), wsChild|wsVisible|wsTabstop|wsClipSiblings|style, 0, 0, 10, 10, n.hwnd, uintptr(id), n.instance, 0)
	if h != 0 {
		send(h, wmSetFont, n.font, 1)
	}
	n.controls[id] = h
	n.visible[id] = true
	n.enabled[id] = true
	return h
}
func (n *nativeUI) move(id, x, y, w, h int) {
	if w < 1 {
		w = 1
	}
	if v := n.controls[id]; v != 0 {
		pMoveWindow.Call(v, uintptr(n.scale(x)), uintptr(n.scale(y)), uintptr(n.scale(w)), uintptr(n.scale(h)), 1)
	}
}
func (n *nativeUI) enable(id int, enabled bool) {
	if v, ok := n.enabled[id]; ok && v == enabled {
		return
	}
	n.enabled[id] = enabled
	v := uintptr(0)
	if enabled {
		v = 1
	}
	pEnableWindow.Call(n.controls[id], v)
}
func (n *nativeUI) show(id int, visible bool) {
	if v, ok := n.visible[id]; ok && v == visible {
		return
	}
	n.visible[id] = visible
	v := uintptr(0)
	if visible {
		v = 5
	}
	pShowWindow.Call(n.controls[id], v)
}
func (n *nativeUI) textOf(id int) string {
	h := n.controls[id]
	l, _, _ := pGetWindowTextLength.Call(h)
	if l == 0 || l > 8192 {
		return ""
	}
	b := make([]uint16, l+1)
	pGetWindowText.Call(h, uintptr(unsafe.Pointer(&b[0])), l+1)
	return syscall.UTF16ToString(b)
}
func (n *nativeUI) initControls() {
	n.controls = map[int]uintptr{}
	n.enabled = map[int]bool{}
	n.visible = map[int]bool{}
	n.brushes = map[uintptr]uintptr{}
	n.pens = map[uintptr]uintptr{}
	n.control(idStream, "BUTTON", "Iniciar transmissão", bsOwnerDraw)
	n.control(idStop, "BUTTON", "Parar transmissão", bsOwnerDraw)
	n.control(idRecover, "BUTTON", "Resgatar gravação", bsOwnerDraw)
	n.control(idSettings, "BUTTON", "Configurações", bsOwnerDraw)
	n.control(idUpdate, "BUTTON", "Verificar atualizações", bsOwnerDraw)
	label := "Tema escuro"
	if n.dark {
		label = "Tema claro"
	}
	n.control(idTheme, "BUTTON", label, bsOwnerDraw)
	n.control(idMinus, "BUTTON", "−", bsOwnerDraw)
	n.control(idPlus, "BUTTON", "+", bsOwnerDraw)
	n.control(idReset, "BUTTON", "Restaurar", bsOwnerDraw)
	h := n.control(idGain, "msctls_trackbar32", "", 0x0010)
	send(h, tbmSetRange, 1, uintptr(96<<16))
	send(h, tbmSetPos, 1, uintptr(math.Round((n.c.status().Gain+30)*2)))
	n.peak = [2]float64{floorDB, floorDB}
	n.recordingStarted = time.Now()
	n.diskChan = make(chan recordingDisk, 1)
}
func (n *nativeUI) moveRect(id int, r uiRect) { n.move(id, r.X, r.Y, r.W, r.H) }
func (n *nativeUI) layout() {
	var px winRect
	pGetClientRect.Call(n.hwnd, uintptr(unsafe.Pointer(&px)))
	if px.Right <= 0 || px.Bottom <= 0 {
		return
	}
	n.geometry = desktopGeometry(int(float64(px.Right)/n.dpi), int(float64(px.Bottom)/n.dpi))
	g := n.geometry
	for id, r := range map[int]uiRect{idStream: g.Stream, idStop: g.Stop, idRecover: g.Recover, idSettings: g.Settings, idTheme: g.Theme, idGain: g.Slider, idReset: g.Reset, idMinus: g.Minus, idPlus: g.Plus} {
		n.moveRect(id, r)
	}
	n.move(idUpdate, g.Theme.X-182, g.Theme.Y, 172, g.Theme.H)
	n.update()
	pInvalidateRect.Call(n.hwnd, 0, 0)
}
func (n *nativeUI) invalidate(r uiRect) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	px := n.rect(r.X, r.Y, r.W, r.H)
	pInvalidateRect.Call(n.hwnd, uintptr(unsafe.Pointer(&px)), 0)
}
func (n *nativeUI) selected() string { return n.c.status().PreferredDevice }
func (n *nativeUI) syncControls(s Status) {
	n.show(idStream, !s.Running)
	n.show(idStop, s.Running)
	n.enable(idStream, s.FFmpegFound && s.AutoConfigured && s.PreferredDevice != "")
	n.enable(idMinus, s.Gain > -30)
	n.enable(idPlus, s.Gain < 18)
}
func (n *nativeUI) update() { n.tick(true) }
func (n *nativeUI) tick(forceSync bool) {
	if len(n.controls) == 0 {
		return
	}
	s := n.c.status()
	diff := desktopDiff(n.lastStatus, s)
	oldPeak := n.peak
	now := time.Now()
	if s.Connected && !n.lastStatus.Connected || s.Connected && n.connectedAt.IsZero() {
		n.connectedAt = now
	}
	if !s.Connected {
		n.connectedAt = time.Time{}
	}
	if now.Sub(n.lastClock) >= time.Second {
		n.lastClock = now
		n.invalidate(n.geometry.Clock)
		n.invalidate(n.geometry.Elapsed)
	}
	if n.diskChan != nil && n.c.radio != nil {
		store := n.c.radio.store
		select {
		case v := <-n.diskChan:
			n.disk, n.diskPending = v, false
		default:
		}
		if !n.diskPending && now.Sub(n.diskAt) > 30*time.Second {
			n.diskAt = now
			n.diskPending = true
			root := store.root
			ch := n.diskChan
			go func() {
				var free uint64
				path := wstr(root)
				ok, _, _ := pDiskSpace.Call(uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(&free)), 0, 0)
				runtime.KeepAlive(path)
				ch <- recordingDisk{checked: true, available: ok != 0, bytes: free}
			}()
		}
		next := recordingHealth(s, n.disk, now, n.recordingStarted, recordingTimestamp(store.lastWrite.Load()), recordingTimestamp(store.lastSaved.Load()))
		if next != n.recordingDisplay {
			n.recordingDisplay = next
			n.invalidate(n.geometry.RecordPanel)
		}
	}
	if !s.Running && !s.Capturing {
		n.peak = [2]float64{floorDB, floorDB}
	} else {
		for i, p := range [2]float64{s.Input.PeakLeft, s.Input.PeakRight} {
			if p >= n.peak[i] {
				n.peak[i] = p
				n.peakUntil[i] = now.Add(500 * time.Millisecond)
			} else if now.After(n.peakUntil[i]) {
				n.peak[i] = math.Max(p, n.peak[i]-2)
			}
		}
	}
	if s.Clipping {
		n.clipUntil = now.Add(time.Second)
	}
	clip := (s.Running || s.Capturing) && now.Before(n.clipUntil)
	clipChanged := clip != n.clipVisible
	n.clipVisible = clip
	// Store the new frame before triggering any synchronous child paint.
	n.lastStatus = s
	if forceSync || diff.Controls || diff.Gain {
		n.syncControls(s)
	}
	g := n.geometry
	if diff.Header {
		n.invalidate(g.Header)
	}
	if forceSync || diff.Session {
		n.invalidate(g.Left)
	}
	if diff.Recording || forceSync {
		n.invalidate(g.RecordPanel)
	}
	if diff.Gain {
		n.invalidate(g.GainValue)
	}
	if diff.Meters || oldPeak != n.peak {
		n.invalidate(g.InputBlock)
		n.invalidate(g.Output)
	}
	if clipChanged {
		n.invalidate(g.Output)
	}
}
func (n *nativeUI) fail(e error) {
	if e != nil {
		msgbox(n.hwnd, e.Error(), "Estação", 0x30)
	}
	n.update()
}
func (n *nativeUI) changeGain(g float64) {
	g = math.Max(-30, math.Min(18, g))
	send(n.controls[idGain], tbmSetPos, 1, uintptr(math.Round((g+30)*2)))
	if e := n.c.setGain(g); e != nil {
		n.fail(e)
	} else {
		n.tick(false)
	}
}
func (n *nativeUI) applyTheme(dark bool, persist bool) {
	n.dark = dark
	palette(dark)
	label := "Tema escuro"
	theme := "light"
	if dark {
		label = "Tema claro"
		theme = "dark"
	}
	if h := n.controls[idTheme]; h != 0 {
		pSetWindowText.Call(h, uintptr(unsafe.Pointer(wstr(label))))
		pInvalidateRect.Call(h, 0, 0)
	}
	if persist {
		cfg, _ := n.c.stationSnapshot()
		cfg.Theme = theme
		if e := n.c.saveStation(cfg); e != nil {
			n.fail(e)
		}
	}
	pInvalidateRect.Call(n.hwnd, 0, 0)
	for _, h := range n.controls {
		pInvalidateRect.Call(h, 0, 0)
	}
	if n.recovery != nil {
		pInvalidateRect.Call(n.recovery.hwnd, 0, 0)
	}
}
func (n *nativeUI) command(id, code int) {
	if code != 0 {
		return
	}
	switch id {
	case idStream:
		n.fail(n.c.radio.startStream(n.selected()))
	case idStop:
		if msgbox(n.hwnd, "Parar a transmissão? A gravação local continuará normalmente.", "Estação", 0x24) == 6 {
			n.c.radio.stopStream()
			n.update()
		}
	case idRecover:
		n.openRecovery()
	case idSettings:
		n.openStationSettings()
	case idUpdate:
		startUpdateCheck(n)
	case idTheme:
		n.applyTheme(!n.dark, true)
	case idMinus:
		n.changeGain(n.c.status().Gain - 1)
	case idPlus:
		n.changeGain(n.c.status().Gain + 1)
	case idReset:
		n.changeGain(0)
	}
}
func (n *nativeUI) fill(dc uintptr, x, y, w, h int, c uintptr) {
	if w <= 0 || h <= 0 {
		return
	}
	r := n.rect(x, y, w, h)
	pFillRect.Call(dc, uintptr(unsafe.Pointer(&r)), n.brush(c))
}
func (n *nativeUI) brush(c uintptr) uintptr {
	if h := n.brushes[c]; h != 0 {
		return h
	}
	h, _, _ := pCreateBrush.Call(c)
	n.brushes[c] = h
	return h
}
func (n *nativeUI) pen(c uintptr) uintptr {
	if c == noBorder {
		h, _, _ := pGetStockObject.Call(8)
		return h
	}
	if h := n.pens[c]; h != 0 {
		return h
	}
	h, _, _ := pCreatePen.Call(0, 1, c)
	n.pens[c] = h
	return h
}
func (n *nativeUI) roundPx(dc uintptr, r winRect, radius int, color, stroke uintptr) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	ob, _, _ := pSelectObject.Call(dc, n.brush(color))
	op, _, _ := pSelectObject.Call(dc, n.pen(stroke))
	d := uintptr(n.scale(radius * 2))
	pRoundRect.Call(dc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom), d, d)
	pSelectObject.Call(dc, op)
	pSelectObject.Call(dc, ob)
}
func (n *nativeUI) round(dc uintptr, r uiRect, radius int, color, stroke uintptr) {
	n.roundPx(dc, n.rect(r.X, r.Y, r.W, r.H), radius, color, stroke)
}
func (n *nativeUI) labelRect(dc uintptr, text string, r uiRect, font, color, flags uintptr) {
	n.label(dc, text, r.X, r.Y, r.W, r.H, font, color, flags)
}
func (n *nativeUI) label(dc uintptr, s string, x, y, w, h int, font, c uintptr, flags uintptr) {
	if w <= 0 || h <= 0 {
		return
	}
	r := n.rect(x, y, w, h)
	old, _, _ := pSelectObject.Call(dc, font)
	pSetTextColor.Call(dc, c)
	pSetBkMode.Call(dc, 1)
	pDrawText.Call(dc, uintptr(unsafe.Pointer(wstr(s))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags|0x0800)
	pSelectObject.Call(dc, old)
}
func meterPercent(v float64) float64 { return math.Max(0, math.Min(1, (v+60)/60)) }
func dbLabel(v float64) string {
	if v <= -59.9 {
		return "−∞"
	}
	return fmt.Sprintf("%.1f", v)
}
func (n *nativeUI) meter(dc uintptr, r uiRect, v, peak float64) {
	const segments = 48
	f := int(math.Round(float64(r.W) * meterPercent(v)))
	for i := 0; i < segments; i++ {
		x := r.X + r.W*i/segments
		end := r.X + r.W*(i+1)/segments - 2
		if end <= x {
			end = x + 1
		}
		n.fill(dc, x, r.Y, end-x, r.H, darkSegment)
		limit := r.X + f
		if x >= limit {
			continue
		}
		if end > limit {
			end = limit
		}
		c := greenBright
		if i >= 38 {
			c = yellow
		}
		if i >= 45 {
			c = rgb(255, 100, 96)
		}
		n.fill(dc, x, r.Y, end-x, r.H, c)
	}
	if peak > floorDB {
		p := r.X + int(float64(r.W)*meterPercent(peak)) - 1
		n.fill(dc, p, r.Y-2, 2, r.H+4, meterText)
	}
}
func (n *nativeUI) drawButton(di *winDrawItem) {
	if di.Hdc == 0 {
		return
	}
	id := int(di.CtlID)
	r := di.Rect
	pFillRect.Call(di.Hdc, uintptr(unsafe.Pointer(&r)), n.brush(panel))
	c, stroke, fg := panel, line, ink
	switch id {
	case idStream, idRecover:
		c, stroke, fg = green, noBorder, accentText
	case idStop:
		c, stroke, fg = panel, line, red
	case idTheme, idSettings, idUpdate, idReset:
		c, stroke = bg, noBorder
		if id == idReset {
			c = panel
			fg = secondary
		}
	}
	if di.ItemState&0x4 != 0 {
		c, stroke, fg = trackBg, line, secondary
	} else if di.ItemState&1 != 0 {
		switch id {
		case idStream, idRecover:
			c = greenSoft
			fg = green
		case idStop:
			c = redSoft
		default:
			c = trackBg
		}
	}
	n.roundPx(di.Hdc, r, 7, c, stroke)
	old, _, _ := pSelectObject.Call(di.Hdc, n.font)
	pSetBkMode.Call(di.Hdc, 1)
	pSetTextColor.Call(di.Hdc, fg)
	pDrawText.Call(di.Hdc, uintptr(unsafe.Pointer(wstr(n.textOf(id)))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), 0x0825)
	pSelectObject.Call(di.Hdc, old)
	if di.ItemState&0x10 != 0 && di.ItemState&0x4 == 0 {
		r.Left += 4
		r.Top += 4
		r.Right -= 4
		r.Bottom -= 4
		// Focus indication is confined to the button; it is never redrawn by the meter.
		pDrawFocusRect.Call(di.Hdc, uintptr(unsafe.Pointer(&r)))
	}
}
func (n *nativeUI) drawTrackbar(d *winCustomDraw) uintptr {
	if d.Stage != 1 || d.Header.HwndFrom != n.controls[idGain] || d.Header.Code != -12 {
		return 0
	}
	var client, channel, thumb winRect
	pGetClientRect.Call(d.Header.HwndFrom, uintptr(unsafe.Pointer(&client)))
	pSendMessage.Call(d.Header.HwndFrom, tbmGetChannelRect, 0, uintptr(unsafe.Pointer(&channel)))
	pSendMessage.Call(d.Header.HwndFrom, tbmGetThumbRect, 0, uintptr(unsafe.Pointer(&thumb)))
	if channel.Right <= channel.Left || thumb.Right <= thumb.Left {
		return 0
	}
	pFillRect.Call(d.Hdc, uintptr(unsafe.Pointer(&client)), n.brush(panel))
	mid := (thumb.Top + thumb.Bottom) / 2
	half := int32(n.scale(3))
	if half < 1 {
		half = 1
	}
	cx := (thumb.Left + thumb.Right) / 2
	track := winRect{channel.Left, mid - half, channel.Right, mid + half}
	n.roundPx(d.Hdc, track, 3, trackBg, noBorder)
	active := track
	active.Right = cx
	n.roundPx(d.Hdc, active, 3, green, noBorder)
	rad := int32(n.scale(9))
	knob := winRect{cx - rad, mid - rad, cx + rad, mid + rad}
	n.roundPx(d.Hdc, knob, 9, panel, green)
	return 4 // CDRF_SKIPDEFAULT: native interaction and keyboard controls remain.
}
func rectIntersects(a, b winRect) bool {
	return a.Left < b.Right && a.Right > b.Left && a.Top < b.Bottom && a.Bottom > b.Top
}
func (n *nativeUI) intersects(r uiRect, p winRect) bool {
	return rectIntersects(n.rect(r.X, r.Y, r.W, r.H), p)
}
func (n *nativeUI) freeBuffer() {
	if n.bufferDC != 0 {
		if n.bufferOld != 0 {
			pSelectObject.Call(n.bufferDC, n.bufferOld)
		}
		if n.bufferBMP != 0 {
			pDeleteObject.Call(n.bufferBMP)
		}
		pDeleteDC.Call(n.bufferDC)
	}
	n.bufferDC = 0
	n.bufferBMP = 0
	n.bufferOld = 0
}
func (n *nativeUI) backBuffer(real uintptr, px winRect) uintptr {
	if n.bufferDC != 0 && n.bufferW == px.Right && n.bufferH == px.Bottom {
		return n.bufferDC
	}
	n.freeBuffer()
	dc, _, _ := pCreateCompatibleDC.Call(real)
	if dc == 0 {
		return 0
	}
	bmp, _, _ := pCreateCompatibleBitmap.Call(real, uintptr(px.Right), uintptr(px.Bottom))
	if bmp == 0 {
		pDeleteDC.Call(dc)
		return 0
	}
	old, _, _ := pSelectObject.Call(dc, bmp)
	n.bufferDC, n.bufferBMP, n.bufferOld = dc, bmp, old
	n.bufferW, n.bufferH = px.Right, px.Bottom
	return dc
}
func (n *nativeUI) paint() {
	var ps winPaint
	real, _, _ := pBeginPaint.Call(n.hwnd, uintptr(unsafe.Pointer(&ps)))
	defer pEndPaint.Call(n.hwnd, uintptr(unsafe.Pointer(&ps)))
	if real == 0 || ps.Rect.Right <= ps.Rect.Left || ps.Rect.Bottom <= ps.Rect.Top {
		return
	}
	var px winRect
	pGetClientRect.Call(n.hwnd, uintptr(unsafe.Pointer(&px)))
	if px.Right <= 0 || px.Bottom <= 0 {
		return
	}
	dc := n.backBuffer(real, px)
	if dc == 0 {
		n.render(real, ps.Rect, px)
		return
	}
	// Draw only the region Windows invalidated, and copy only that region.
	// WS_CLIPCHILDREN also excludes every real HWND from the parent DC.
	pSelectClipRgn.Call(dc, 0)
	pIntersectClipRect.Call(dc, uintptr(ps.Rect.Left), uintptr(ps.Rect.Top), uintptr(ps.Rect.Right), uintptr(ps.Rect.Bottom))
	n.render(dc, ps.Rect, px)
	pSelectClipRgn.Call(dc, 0)
	pBitBlt.Call(real, uintptr(ps.Rect.Left), uintptr(ps.Rect.Top), uintptr(ps.Rect.Right-ps.Rect.Left), uintptr(ps.Rect.Bottom-ps.Rect.Top), dc, uintptr(ps.Rect.Left), uintptr(ps.Rect.Top), 0x00cc0020)
}
func (n *nativeUI) render(dc uintptr, dirty, px winRect) {
	g, s := n.geometry, n.lastStatus
	w, h := int(float64(px.Right)/n.dpi), int(float64(px.Bottom)/n.dpi)
	n.fill(dc, 0, 0, w, h, bg)
	if n.intersects(g.Top, dirty) {
		n.fill(dc, 0, g.Top.bottom()-1, w, 1, line)
		n.round(dc, uiRect{23, 9, 27, 27}, 7, green, noBorder)
		for i, height := range []int{9, 17, 13, 7} {
			n.round(dc, uiRect{29 + i*4, 22 - height/2, 2, height}, 1, accentText, noBorder)
		}
		n.label(dc, "Estação", 60, 7, 100, 31, n.bold, ink, 0x24)
		n.label(dc, "Transmissor e gravador", 150, 8, 200, 29, n.small, secondary, 0x24)
	}
	cfg, _ := n.c.stationSnapshot()
	if n.intersects(g.Header, dirty) {
		n.label(dc, cfg.StationName, g.Header.X, g.Header.Y, g.Header.W-191, g.Header.H, n.title, ink, 0x24|0x8000)
	}
	if n.intersects(g.Clock, dirty) {
		n.label(dc, time.Now().Format("15:04"), g.Clock.X, g.Clock.Y, g.Clock.W, 24, n.bold, ink, 2)
		n.label(dc, time.Now().Format("02/01/2006"), g.Clock.X, g.Clock.Y+24, g.Clock.W, 14, n.small, secondary, 2)
	}
	if n.intersects(g.Left, dirty) {
		n.round(dc, g.Left, 10, panel, line)
		x, y, ww := g.Left.X+16, g.Left.Y, g.Left.W-32
		n.label(dc, "Transmissão", x, y+10, ww-91, 24, n.bold, ink, 0)
		status, msg, col, iconBg := "Fora do ar", "Gravação local continua", secondary, trackBg
		if s.Running {
			status, msg, col, iconBg = "Conectando", s.Message, yellow, trackBg
		}
		if s.Connected {
			status, msg, col, iconBg = "No ar", "Conexão estável", green, greenSoft
		}
		if !s.AutoConfigured {
			status, msg, col = "Configurar", "Confira station.json", red
		}
		n.round(dc, uiRect{x, y + 41, 35, 35}, 8, iconBg, noBorder)
		n.round(dc, uiRect{x + 6, y + 47, 23, 23}, 12, iconBg, col)
		n.round(dc, uiRect{x + 13, y + 54, 9, 9}, 5, col, noBorder)
		n.label(dc, status, x+47, y+39, ww-47, 35, n.title, col, 0x24|0x8000)
		n.labelRect(dc, msg, g.Message, n.small, secondary, 0x24|0x8000)
		elapsed := "—"
		if !n.connectedAt.IsZero() {
			t := int64(time.Since(n.connectedAt) / time.Second)
			elapsed = fmt.Sprintf("%02d:%02d:%02d", t/3600, t/60%60, t%60)
		}
		n.labelRect(dc, elapsed, g.Elapsed, n.small, secondary, 2)
	}
	if n.intersects(g.RecordPanel, dirty) {
		p := g.RecordPanel
		x, y, ww := p.X+16, p.Y, p.W-32
		n.round(dc, p, 10, panel, line)
		status := n.recordingDisplay
		n.label(dc, "Gravações", x, y+10, ww-122, 24, n.bold, ink, 0)
		n.label(dc, status.saved, x+ww-126, y+12, 126, 21, n.small, secondary, 0x26)
		col, diskColor := secondary, ink
		if status.recording {
			col = red
		}
		if status.alert {
			col = warningColor()
		}
		if status.diskAlert {
			diskColor = warningColor()
		}
		n.round(dc, uiRect{x + 3, y + 41, 10, 10}, 5, col, noBorder)
		n.label(dc, status.title, x+23, y+32, ww-23, 29, n.bold, ink, 0x24|0x8000)
		n.label(dc, status.detail, x, y+59, ww, 20, n.small, secondary, 0x24|0x8000)
		n.fill(dc, x, g.Disk.Y-3, ww, 1, line)
		n.label(dc, "Espaço em disco", x, g.Disk.Y, ww/2, g.Disk.H, n.small, secondary, 0x24)
		n.label(dc, status.disk, x+ww/2, g.Disk.Y, ww/2, g.Disk.H, n.small, diskColor, 0x26)
	}
	if n.intersects(g.Right, dirty) {
		n.round(dc, g.Right, 10, panel, line)
		n.label(dc, "Áudio", g.Right.X+18, g.Right.Y+11, 72, 27, n.bold, ink, 0)
		n.labelRect(dc, strings.TrimPrefix(s.PreferredDevice, "dshow:audio="), g.Source, n.small, secondary, 2|0x8000)
		if n.intersects(g.InputBlock, dirty) {
			n.round(dc, g.InputBlock, 8, darkMeter, noBorder)
			n.label(dc, "Nível de entrada", g.InputBlock.X+12, g.InputBlock.Y+7, g.InputBlock.W-76, 20, n.small, meterText, 0)
			n.label(dc, "dBFS", g.InputBlock.right()-62, g.InputBlock.Y+7, 50, 20, n.small, meterMuted, 2)
			n.label(dc, "L", g.InputBlock.X+11, g.InputL.Y, 15, g.InputL.H, n.font, meterMuted, 0x24)
			n.label(dc, "R", g.InputBlock.X+11, g.InputR.Y, 15, g.InputR.H, n.font, meterMuted, 0x24)
			n.meter(dc, g.InputL, s.Input.Left, n.peak[0])
			n.meter(dc, g.InputR, s.Input.Right, n.peak[1])
			n.label(dc, dbLabel(s.Input.Left), g.InputL.right()+8, g.InputL.Y, 46, g.InputL.H, n.mono, meterText, 0x26)
			n.label(dc, dbLabel(s.Input.Right), g.InputR.right()+8, g.InputR.Y, 46, g.InputR.H, n.mono, meterText, 0x26)
			for i, v := range []string{"−60", "−48", "−36", "−24", "−12", "0"} {
				x := g.Scale.X + g.Scale.W*i/5 - 15
				n.label(dc, v, x, g.Scale.Y, 30, g.Scale.H, n.small, meterMuted, 1)
			}
		}
		n.labelRect(dc, "Volume da transmissão", g.GainLabel, n.bold, ink, 0x24|0x8000)
		n.labelRect(dc, fmt.Sprintf("%+.1f dB", s.Gain), g.GainValue, n.title, green, 2)
		yy := g.Slider.bottom()
		n.label(dc, "−30 dB", g.Slider.X, yy, 59, 17, n.small, secondary, 0)
		n.label(dc, "0", g.Slider.X+g.Slider.W*30/48-15, yy, 30, 17, n.small, secondary, 1)
		n.label(dc, "+18 dB", g.Slider.right()-59, yy, 59, 17, n.small, secondary, 2)
		if n.intersects(g.Output, dirty) {
			n.fill(dc, g.Output.X, g.Output.Y-7, g.Output.W, 1, line)
			out := math.Max(s.Output.Left, s.Output.Right)
			n.label(dc, "Nível de saída", g.Output.X, g.Output.Y, g.Output.W-204, 18, n.small, ink, 0x24)
			health, col := "Áudio normal", green
			if !s.Capturing {
				health, col = "Sem entrada", secondary
			} else if n.clipVisible {
				health, col = "Som alto · reduza o volume", red
			} else if out < -40 {
				health, col = "Som baixo", secondary
			}
			n.labelRect(dc, health, g.Clip, n.small, col, 0x26)
			bar := uiRect{g.Output.X, g.Output.Y + 28, g.Output.W - 80, 8}
			n.round(dc, bar, 4, trackBg, noBorder)
			active := bar
			active.W = int(float64(bar.W) * meterPercent(out))
			if active.W > 0 {
				n.round(dc, active, 4, col, noBorder)
			}
			n.label(dc, dbLabel(out)+" dB", bar.right()+7, bar.Y-7, 73, 22, n.small, secondary, 0x26)
		}
	}
	if n.intersects(g.Footer, dirty) {
		n.labelRect(dc, "MP3 · 128 kbps · 44,1 kHz · Estéreo", g.Footer, n.small, secondary, 2)
	}
}
func windowProc(hwnd uintptr, m uint32, w, l uintptr) uintptr {
	n := desktop
	if n == nil {
		r, _, _ := pDefWindowProc.Call(hwnd, uintptr(m), w, l)
		return r
	}
	switch m {
	case wmEraseBg:
		return 1
	case wmPaint:
		if n.hwnd != 0 && n.font != 0 {
			n.paint()
			return 0
		}
	case wmSize:
		if n.hwnd != 0 && len(n.controls) > 0 {
			n.layout()
			return 0
		}
	case wmGetMinMax:
		v := (*winMinMax)(unsafe.Pointer(l))
		v.MinTrackSize.X = int32(n.scale(900))
		v.MinTrackSize.Y = int32(n.scale(520))
		return 0
	case wmDrawItem:
		if l != 0 {
			d := (*winDrawItem)(unsafe.Pointer(l))
			if d.CtlType == 4 && n.controls[int(d.CtlID)] == d.HwndItem && n.brushes != nil {
				n.drawButton(d)
				return 1
			}
		}
	case wmNotify:
		if l != 0 {
			head := (*winNMHeader)(unsafe.Pointer(l))
			if head.Code == -12 && head.HwndFrom == n.controls[idGain] && n.brushes != nil {
				return n.drawTrackbar((*winCustomDraw)(unsafe.Pointer(l)))
			}
		}
	case wmCommand:
		n.command(int(w&0xffff), int((w>>16)&0xffff))
		return 0
	case wmHScroll:
		if l == n.controls[idGain] {
			g := float64(send(l, tbmGetPos, 0, 0))/2 - 30
			if e := n.c.setGain(g); e != nil {
				n.fail(e)
			}
			n.tick(false)
		}
		return 0
	case wmTimer:
		n.tick(false)
		n.handleUpdateResult()
		return 0
	case wmAppRefresh:
		return 0
	case wmCtlColorStatic:
		if l == n.controls[idAuto] && n.brushes != nil {
			pSetBkMode.Call(w, 1)
			pSetBkColor.Call(w, panel)
			pSetTextColor.Call(w, ink)
			return n.brush(panel)
		}
		r, _, _ := pDefWindowProc.Call(hwnd, uintptr(m), w, l)
		return r
	case wmClose:
		s := n.c.status()
		if s.Running || s.AutoActive || s.Capturing || s.Recording {
			if msgbox(hwnd, "Encerrar o aplicativo? A gravação e a transmissão serão interrompidas.", "Estação", 0x24) != 6 {
				return 0
			}
		}
		n.cancel()
		pDestroyWindow.Call(hwnd)
		return 0
	case wmAppClose:
		pDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		pKillTimer.Call(hwnd, 1)
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, uintptr(m), w, l)
	return r
}
func runWindowsDesktop(c *Controller, ctx context.Context, cancel context.CancelFunc) {
	_, _, _ = pSetDPIAware.Call()
	var common = struct{ Size, ICC uint32 }{8, 0x4}
	pInitCommonControls.Call(uintptr(unsafe.Pointer(&common)))
	instance, _, _ := pGetModule.Call(0)
	cursor, _, _ := pLoadCursor.Call(0, 32512)
	n := &nativeUI{c: c, cancel: cancel, instance: instance, dpi: 1, lastStatus: c.status()}
	defer func() {
		cancel()
		n.updateWorkers.Wait()
		if n.updateResults != nil {
			result := <-n.updateResults
			if result.prepared != nil {
				_ = os.RemoveAll(result.prepared.dir)
			}
		}
	}()
	cfg, _ := c.stationSnapshot()
	n.dark = cfg.Theme == "dark"
	palette(n.dark)
	desktop = n
	defer func() { desktop = nil }()
	className := "RadioLiderancaNative"
	classNamePtr := wstr(className)
	largeIcon, smallIcon := stationWindowIcons(instance)
	wc := winClass{Size: uint32(unsafe.Sizeof(winClass{})), Style: 3, WndProc: syscall.NewCallback(windowProc), Instance: instance, Icon: largeIcon, IconSm: smallIcon, Cursor: cursor, ClassName: uintptr(unsafe.Pointer(classNamePtr))}
	r, _, _ := pRegisterClass.Call(uintptr(unsafe.Pointer(&wc)))
	runtime.KeepAlive(classNamePtr)
	if r == 0 {
		showAppError("Não foi possível registrar a janela.")
		return
	}
	hwnd, _, _ := pCreateWindow.Call(0, uintptr(unsafe.Pointer(wstr(className))), uintptr(unsafe.Pointer(wstr("Estação — Transmissor e gravador"))), wsOverlappedWindow|wsClipChildren, 0x80000000, 0x80000000, 1180, 620, 0, 0, instance, 0)
	if hwnd == 0 {
		showAppError("Não foi possível criar a janela.")
		return
	}
	n.hwnd = hwnd
	if pGetDPIForWindow.Find() == nil {
		if d, _, _ := pGetDPIForWindow.Call(hwnd); d > 0 {
			n.dpi = float64(d) / 96
		}
	}
	var work winRect
	if ok, _, _ := pSystemParametersInfo.Call(0x0030, 0, uintptr(unsafe.Pointer(&work)), 0); ok != 0 {
		aw, ah := float64(work.Right-work.Left), float64(work.Bottom-work.Top)
		n.dpi = math.Min(n.dpi, math.Min(aw/900, ah/535))
		if n.dpi < 0.8 {
			n.dpi = 0.8
		}
		ww := int(math.Min(float64(n.scale(1180)), aw))
		hh := int(math.Min(float64(n.scale(620)), ah))
		x := int(work.Left) + (int(aw)-ww)/2
		y := int(work.Top) + (int(ah)-hh)/2
		pSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), uintptr(ww), uintptr(hh), 0x0004)
	}
	n.font = n.fontOf(15, 400, "Segoe UI")
	n.small = n.fontOf(13, 400, "Segoe UI")
	n.bold = n.fontOf(19, 600, "Segoe UI")
	n.title = n.fontOf(27, 700, "Segoe UI")
	n.mono = n.fontOf(14, 600, "Consolas")
	defer func() {
		n.freeBuffer()
		for _, v := range n.brushes {
			if v != 0 {
				pDeleteObject.Call(v)
			}
		}
		for _, v := range n.pens {
			if v != 0 {
				pDeleteObject.Call(v)
			}
		}
		for _, f := range []uintptr{n.font, n.small, n.bold, n.title, n.mono} {
			if f != 0 {
				pDeleteObject.Call(f)
			}
		}
	}()
	n.initControls()
	n.layout()
	pSetTimer.Call(hwnd, 1, 100, 0)
	pShowWindow.Call(hwnd, 5)
	pUpdateWindow.Call(hwnd)
	finishStationUpdate(os.Args[1:])
	go func() { <-ctx.Done(); pPostMessage.Call(hwnd, wmAppClose, 0, 0) }()
	var m winMsg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		if n.settings != nil {
			if handled, _, _ := pIsDialogMessage.Call(n.settings.hwnd, uintptr(unsafe.Pointer(&m))); handled != 0 {
				continue
			}
		}
		if n.recovery != nil {
			if handled, _, _ := pIsDialogMessage.Call(n.recovery.hwnd, uintptr(unsafe.Pointer(&m))); handled != 0 {
				continue
			}
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}
