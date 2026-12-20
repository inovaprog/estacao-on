//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var (
	pIsDialogMessage    = user32.NewProc("IsDialogMessageW")
	pSetForeground      = user32.NewProc("SetForegroundWindow")
	pSetFocus           = user32.NewProc("SetFocus")
	pGetWindowRect      = user32.NewProc("GetWindowRect")
	pAdjustWindowRectEx = user32.NewProc("AdjustWindowRectEx")
	pGetKnownFolder     = syscall.NewLazyDLL("shell32.dll").NewProc("SHGetKnownFolderPath")
	pCoTaskMemFree      = syscall.NewLazyDLL("ole32.dll").NewProc("CoTaskMemFree")
)

// Resolve the actual Desktop, including a folder redirected to OneDrive.
func windowsDesktopPath() (string, error) {
	id := struct {
		D1     uint32
		D2, D3 uint16
		D4     [8]byte
	}{0xB4BFCC3A, 0xDB2C, 0x424C, [8]byte{0xB0, 0x29, 0x7F, 0xE9, 0x9A, 0x87, 0xC6, 0x41}}
	var ptr *uint16
	res, _, _ := pGetKnownFolder.Call(uintptr(unsafe.Pointer(&id)), 0, 0, uintptr(unsafe.Pointer(&ptr)))
	if int32(res) < 0 || ptr == nil {
		return "", errors.New("Não foi possível localizar a Área de Trabalho do Windows.")
	}
	defer pCoTaskMemFree.Call(uintptr(unsafe.Pointer(ptr)))
	var text []uint16
	for i := 0; i < 32768; i++ {
		v := *(*uint16)(unsafe.Add(unsafe.Pointer(ptr), i*2))
		if v == 0 {
			return syscall.UTF16ToString(text), nil
		}
		text = append(text, v)
	}
	return "", errors.New("Área de Trabalho inválida.")
}

const (
	recFromDate         = 201
	recFromHour         = 202
	recFromMinute       = 203
	recToDate           = 204
	recToHour           = 205
	recToMinute         = 206
	recGenerate         = 207
	recClose            = 208
	rec15min            = 209
	rec1hour            = 210
	rec2hours           = 211
	dtmGetSystemTime    = 0x1001
	dtmSetSystemTime    = 0x1002
	dtmSetRange         = 0x1004
	dtmSetFormat        = 0x1032 // Unicode
	dtmSetMonthCalColor = 0x1006
)

var recoveryFieldIDs = [2][3]int{{recFromDate, recFromHour, recFromMinute}, {recToDate, recToHour, recToMinute}}
var recoveryShortcutIDs = [3]int{rec15min, rec1hour, rec2hours}
var recoveryInputIDs = []int{recFromDate, recFromHour, recFromMinute, recToDate, recToHour, recToMinute, rec15min, rec1hour, rec2hours}

type winSystemTime struct{ Year, Month, DayOfWeek, Day, Hour, Minute, Second, Millisecond uint16 }

func recoverySystemTime(t time.Time) winSystemTime {
	return winSystemTime{uint16(t.Year()), uint16(t.Month()), uint16(t.Weekday()), uint16(t.Day()), uint16(t.Hour()), uint16(t.Minute()), uint16(t.Second()), 0}
}

type recoveryResult struct {
	result archiveExport
	err    error
}
type recoverDialog struct {
	n                    *nativeUI
	hwnd                 uintptr
	controls             map[int]uintptr
	result               chan recoveryResult
	layout               recoveryLayout
	busy, ready, setting bool
	cancel               context.CancelFunc
	status, duration     string
	statusColor          uintptr
	timelineResult       chan recoveryTimeline
	timelineData         recoveryTimeline
	timelineChecked      time.Time
	timelineBusy         bool
	dragging             bool
	dragWindow           timeSpan
	dragStart            time.Time
}

func (d *recoverDialog) control(id int, class, label string, style, ex uintptr, r uiRect) uintptr {
	n := d.n
	hwnd, _, _ := pCreateWindow.Call(ex, uintptr(unsafe.Pointer(wstr(class))), uintptr(unsafe.Pointer(wstr(label))),
		wsVisible|wsChild|wsTabstop|style, uintptr(n.scale(r.X)), uintptr(n.scale(r.Y)), uintptr(n.scale(r.W)), uintptr(n.scale(r.H)), d.hwnd, uintptr(id), n.instance, 0)
	d.controls[id] = hwnd
	if hwnd != 0 {
		send(hwnd, wmSetFont, n.font, 1)
	}
	return hwnd
}

func (d *recoverDialog) datePicker(id int, r uiRect, now time.Time) {
	h := d.control(id, "SysDateTimePick32", "", 0, 0, r)
	if h == 0 {
		return
	}
	format := wstr("dd/MM/yyyy")
	send(h, dtmSetFormat, 0, uintptr(unsafe.Pointer(format)))
	runtime.KeepAlive(format)
	// Restrict the calendar to the 30 days available for recovery.
	min := now.Add(-archiveRetention)
	min = time.Date(min.Year(), min.Month(), min.Day(), 0, 0, 0, 0, now.Location())
	max := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, now.Location())
	if id == recToDate {
		// Display shortcuts that end tomorrow so range validation can reject them.
		max = max.AddDate(0, 0, 1)
	}
	rng := [2]winSystemTime{recoverySystemTime(min), recoverySystemTime(max)}
	send(h, dtmSetRange, 3, uintptr(unsafe.Pointer(&rng[0])))
	for i, c := range []uintptr{panel, ink, green, panel, panel, secondary} {
		send(h, dtmSetMonthCalColor, uintptr(i), c)
	}
}

func (d *recoverDialog) combo(id int, r uiRect, count int) {
	// Height includes the dropdown. Only the selection row is visible when
	// collapsed. Hours and minutes can be selected without typing any text.
	r.H = 240
	h := d.control(id, "COMBOBOX", "", 0x0003|0x00200000, 0, r)
	if h == 0 {
		return
	}
	send(h, cbSetItemHeight, ^uintptr(0), uintptr(d.n.scale(28)))
	send(h, cbSetItemHeight, 0, uintptr(d.n.scale(24)))
	for i := 0; i < count; i++ {
		p := wstr(fmt.Sprintf("%02d", i))
		send(h, cbAddString, 0, uintptr(unsafe.Pointer(p)))
		runtime.KeepAlive(p)
	}
}

func (d *recoverDialog) button(id int, label string, r uiRect) {
	d.control(id, "BUTTON", label, bsOwnerDraw, 0, r)
}
func (d *recoverDialog) setButton(id int, text string) {
	h := d.controls[id]
	pSetWindowText.Call(h, uintptr(unsafe.Pointer(wstr(text))))
	pInvalidateRect.Call(h, 0, 0)
}
func (d *recoverDialog) readMoment(index int) time.Time {
	var date winSystemTime
	ids := recoveryFieldIDs[index]
	if send(d.controls[ids[0]], dtmGetSystemTime, 0, uintptr(unsafe.Pointer(&date))) != 0 {
		return time.Time{}
	}
	hour := int32(send(d.controls[ids[1]], cbGetCurSel, 0, 0))
	minute := int32(send(d.controls[ids[2]], cbGetCurSel, 0, 0))
	if hour < 0 || hour > 23 || minute < 0 || minute > 59 || date.Year < 1 || date.Month < 1 || date.Month > 12 || date.Day < 1 || date.Day > 31 {
		return time.Time{}
	}
	t := time.Date(int(date.Year), time.Month(date.Month), int(date.Day), int(hour), int(minute), 0, 0, time.Local)
	if t.Year() != int(date.Year) || t.Month() != time.Month(date.Month) || t.Day() != int(date.Day) || t.Hour() != int(hour) || t.Minute() != int(minute) {
		return time.Time{}
	}
	return t
}
func (d *recoverDialog) setMoment(index int, t time.Time) {
	ids := recoveryFieldIDs[index]
	date := recoverySystemTime(t)
	send(d.controls[ids[0]], dtmSetSystemTime, 0, uintptr(unsafe.Pointer(&date)))
	send(d.controls[ids[1]], cbSetCurSel, uintptr(t.Hour()), 0)
	send(d.controls[ids[2]], cbSetCurSel, uintptr(t.Minute()), 0)
}
func (d *recoverDialog) applyShortcut(duration time.Duration) {
	if d.busy {
		return
	}
	if to := recoveryShortcutEnd(d.readMoment(0), duration); !to.IsZero() {
		d.setting = true
		d.setMoment(1, to)
		d.setting = false
	}
	d.selectionChanged()
}
func (d *recoverDialog) setStatus(message string, color uintptr) {
	d.status, d.statusColor = message, color
	r := d.n.rect(d.layout.Status.X, d.layout.Status.Y, d.layout.Status.W, d.layout.Status.H)
	pInvalidateRect.Call(d.hwnd, uintptr(unsafe.Pointer(&r)), 0)
}
func (d *recoverDialog) selectionChanged() {
	if !d.ready || d.setting || d.busy {
		return
	}
	from, to := d.readMoment(0), d.readMoment(1)
	d.duration = recoveryDurationLabel(from, to)
	if e := recoveryRangeError(from, to, time.Now()); e != nil {
		d.duration = "Duração: —"
		d.setStatus(e.Error(), red)
		pEnableWindow.Call(d.controls[recGenerate], 0)
	} else {
		d.setStatus("Escolha o nome e a pasta ao salvar o MP3.", secondary)
		pEnableWindow.Call(d.controls[recGenerate], 1)
	}
	r := d.n.rect(d.layout.Duration.X, d.layout.Duration.Y, d.layout.Duration.W, d.layout.Duration.H)
	pInvalidateRect.Call(d.hwnd, uintptr(unsafe.Pointer(&r)), 0)
	d.invalidateTimeline()
}
func (d *recoverDialog) setBusy(busy bool) {
	d.busy = busy
	enabled := uintptr(1)
	if busy {
		enabled = 0
	}
	for _, id := range recoveryInputIDs {
		pEnableWindow.Call(d.controls[id], enabled)
	}
	pEnableWindow.Call(d.controls[recGenerate], enabled)
	if busy {
		d.setButton(recGenerate, "Gerando MP3...")
		d.setButton(recClose, "Cancelar")
	} else {
		d.setButton(recGenerate, "Salvar MP3")
		d.setButton(recClose, "Fechar")
	}
}

func (d *recoverDialog) generate() {
	if d.busy {
		return
	}
	from, to := d.readMoment(0), d.readMoment(1)
	if e := recoveryRangeError(from, to, time.Now()); e != nil {
		d.setStatus(e.Error(), red)
		return
	}
	path, e := windowsDesktopPath()
	if e != nil {
		d.setStatus(e.Error(), red)
		return
	}
	output, e := chooseArchiveOutput(d.hwnd, path, archiveBaseName(from, to)+".mp3")
	if e != nil {
		d.setStatus(e.Error(), red)
		return
	}
	if output == nil {
		return
	}
	ctx, cancel := context.WithCancel(d.n.c.radio.ctx)
	d.cancel = cancel
	d.setBusy(true)
	d.setStatus("Preparando o arquivo. A transmissão e a gravação continuam normalmente.", green)
	result := d.result
	r := d.n.c.radio
	r.exports.Add(1)
	go func() {
		defer r.exports.Done()
		p, e := r.store.exportTo(ctx, r.c.ffmpeg, path, from, to, output)
		cancel()
		result <- recoveryResult{p, e}
	}()
}
func (d *recoverDialog) tick() {
	d.refreshTimeline()
	select {
	case r := <-d.result:
		d.cancel = nil
		d.setBusy(false)
		if r.err != nil {
			d.setStatus(r.err.Error(), red)
		} else {
			if r.result.Missing > 60*time.Millisecond {
				d.setStatus("MP3 parcial. Recuperados "+formatArchiveDuration(r.result.Available)+" de "+formatArchiveDuration(r.result.Requested)+".\n"+r.result.Path, warningColor())
			} else {
				d.setStatus("MP3 salvo.\n"+r.result.Path, green)
			}
		}
	default:
	}
}

func (d *recoverDialog) paint() {
	n, g := d.n, d.layout
	var ps winPaint
	dc, _, _ := pBeginPaint.Call(d.hwnd, uintptr(unsafe.Pointer(&ps)))
	defer pEndPaint.Call(d.hwnd, uintptr(unsafe.Pointer(&ps)))
	if dc == 0 {
		return
	}
	n.fill(dc, 0, 0, g.Bounds.W, g.Bounds.H, bg)
	n.labelRect(dc, "Resgatar gravação", g.Header, n.title, ink, 0)
	n.labelRect(dc, "Selecione um período dos últimos 30 dias.", g.Subheading, n.font, secondary, 0)
	n.labelRect(dc, "Duração", g.ShortcutLabel, n.font, secondary, 0x24)
	n.round(dc, g.Card, 12, panel, line)
	for i, label := range []string{"Data", "Hora", "Minuto"} {
		n.labelRect(dc, label, g.ColumnLabels[i], n.small, secondary, 0)
	}
	n.labelRect(dc, "Início", g.RowLabels[0], n.bold, ink, 0x24)
	n.labelRect(dc, "Fim", g.RowLabels[1], n.bold, ink, 0x24)
	n.fill(dc, 42, 220, 519, 1, line)
	n.round(dc, g.Duration, 7, greenSoft, noBorder)
	n.label(dc, d.duration, g.Duration.X+12, g.Duration.Y, g.Duration.W-24, g.Duration.H, n.font, green, 0x24)
	d.paintTimeline(dc)
	n.labelRect(dc, d.status, g.Status, n.small, d.statusColor, 0x10)
}
func (d *recoverDialog) drawButton(di *winDrawItem) {
	if di.Hdc == 0 {
		return
	}
	n := d.n
	r := di.Rect
	pFillRect.Call(di.Hdc, uintptr(unsafe.Pointer(&r)), n.brush(bg))
	c, stroke, fg := panel, line, ink
	if int(di.CtlID) == recGenerate {
		c, stroke, fg = green, noBorder, accentText
	}
	if di.ItemState&4 != 0 {
		c, stroke, fg = trackBg, line, secondary
	} else if di.ItemState&1 != 0 {
		if int(di.CtlID) == recGenerate {
			c, fg = greenSoft, green
		} else {
			c = trackBg
		}
	}
	n.roundPx(di.Hdc, r, 8, c, stroke)
	var b [128]uint16
	pGetWindowText.Call(di.HwndItem, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	previous, _, _ := pSelectObject.Call(di.Hdc, n.font)
	pSetBkMode.Call(di.Hdc, 1)
	pSetTextColor.Call(di.Hdc, fg)
	pDrawText.Call(di.Hdc, uintptr(unsafe.Pointer(&b[0])), ^uintptr(0), uintptr(unsafe.Pointer(&r)), 0x0825)
	pSelectObject.Call(di.Hdc, previous)
	if di.ItemState&0x10 != 0 && di.ItemState&4 == 0 {
		r.Left += 4
		r.Top += 4
		r.Right -= 4
		r.Bottom -= 4
		pDrawFocusRect.Call(di.Hdc, uintptr(unsafe.Pointer(&r)))
	}
}

func recoveryProc(hwnd uintptr, m uint32, w, l uintptr) uintptr {
	n := desktop
	if n != nil && n.recovery != nil && n.recovery.hwnd == hwnd {
		d := n.recovery
		switch m {
		case wmRecoveryDown, wmRecoveryMove, wmRecoveryUp, wmRecoveryCaptureLost:
			if d.timelineMouse(m, l) {
				return 0
			}
		case wmEraseBg:
			return 1
		case wmPaint:
			d.paint()
			return 0
		case wmDrawItem:
			if l != 0 {
				di := (*winDrawItem)(unsafe.Pointer(l))
				if di.CtlType == 4 && d.controls[int(di.CtlID)] == di.HwndItem {
					d.drawButton(di)
					return 1
				}
			}
		case wmNotify:
			if l != 0 {
				hdr := (*winNMHeader)(unsafe.Pointer(l))
				if hdr.Code == -759 {
					d.selectionChanged()
				}
			}
		case wmCommand:
			id, code := int(w&0xffff), int(w>>16&0xffff)
			if code == 0 {
				switch id {
				case recGenerate, 1:
					d.generate()
				case recClose, 2:
					pDestroyWindow.Call(hwnd)
				case rec15min:
					d.applyShortcut(15 * time.Minute)
				case rec1hour:
					d.applyShortcut(time.Hour)
				case rec2hours:
					d.applyShortcut(2 * time.Hour)
				}
			} else if code == 1 {
				d.selectionChanged()
			} // CBN_SELCHANGE
			return 0
		case wmTimer:
			d.tick()
			return 0
		case wmClose:
			pDestroyWindow.Call(hwnd)
			return 0
		case wmDestroy:
			if d.cancel != nil {
				d.cancel()
			}
			pKillTimer.Call(hwnd, 1)
			n.recovery = nil
			return 0
		}
	}
	v, _, _ := pDefWindowProc.Call(hwnd, uintptr(m), w, l)
	return v
}

func (n *nativeUI) openRecovery() {
	if d := n.recovery; d != nil {
		pSetForeground.Call(d.hwnd)
		return
	}
	// Register the native Windows calendar/date picker (common controls).
	common := struct{ Size, ICC uint32 }{8, 0x100}
	if ok, _, _ := pInitCommonControls.Call(uintptr(unsafe.Pointer(&common))); ok == 0 {
		n.fail(errors.New("Não foi possível inicializar o calendário do Windows."))
		return
	}
	name := wstr("RadioLiderancaRecovery")
	if !n.recoverClass {
		cursor, _, _ := pLoadCursor.Call(0, 32512)
		largeIcon, smallIcon := stationWindowIcons(n.instance)
		wc := winClass{Size: uint32(unsafe.Sizeof(winClass{})), Style: 3, WndProc: syscall.NewCallback(recoveryProc), Instance: n.instance, Icon: largeIcon, IconSm: smallIcon, Cursor: cursor, Background: 0, ClassName: uintptr(unsafe.Pointer(name))}
		ok, _, _ := pRegisterClass.Call(uintptr(unsafe.Pointer(&wc)))
		if ok == 0 {
			n.fail(errors.New("Não foi possível abrir a janela de gravações."))
			return
		}
		n.recoverClass = true
	}
	g := recoveryGeometry()
	const style = 0x00c80000 | wsClipChildren
	const exStyle = 0x00010000
	outer := n.rect(0, 0, g.Bounds.W, g.Bounds.H)
	pAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&outer)), style, 0, exStyle)
	ww, hh := outer.Right-outer.Left, outer.Bottom-outer.Top
	var owner, work winRect
	pGetWindowRect.Call(n.hwnd, uintptr(unsafe.Pointer(&owner)))
	x, y := owner.Left+(owner.Right-owner.Left-ww)/2, owner.Top+(owner.Bottom-owner.Top-hh)/2
	if ok, _, _ := pSystemParametersInfo.Call(0x0030, 0, uintptr(unsafe.Pointer(&work)), 0); ok != 0 {
		if x+ww > work.Right {
			x = work.Right - ww
		}
		if x < work.Left {
			x = work.Left
		}
		if y+hh > work.Bottom {
			y = work.Bottom - hh
		}
		if y < work.Top {
			y = work.Top
		}
	}
	hwnd, _, _ := pCreateWindow.Call(exStyle, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(wstr("Estação — Gravações"))), style, uintptr(x), uintptr(y), uintptr(ww), uintptr(hh), n.hwnd, 0, n.instance, 0)
	runtime.KeepAlive(name)
	if hwnd == 0 {
		n.fail(errors.New("Não foi possível abrir a janela de gravações."))
		return
	}
	d := &recoverDialog{n: n, hwnd: hwnd, controls: map[int]uintptr{}, result: make(chan recoveryResult, 1), timelineResult: make(chan recoveryTimeline, 1), layout: g, statusColor: secondary}
	n.recovery = d
	for i, label := range []string{"15 minutos", "1 hora", "2 horas"} {
		d.button(recoveryShortcutIDs[i], label, g.Shortcuts[i])
	}
	now := time.Now().In(time.Local)
	for i, ids := range recoveryFieldIDs {
		d.datePicker(ids[0], g.Fields[i][0], now)
		d.combo(ids[1], g.Fields[i][1], 24)
		d.combo(ids[2], g.Fields[i][2], 60)
	}
	d.button(recGenerate, "Salvar MP3", g.Generate)
	d.button(recClose, "Fechar", g.Close)
	for _, h := range d.controls {
		if h == 0 {
			pDestroyWindow.Call(hwnd)
			n.fail(errors.New("Não foi possível criar os controles de data e hora."))
			return
		}
	}
	from, to := recentRecoveryRange(now, 15*time.Minute)
	d.setMoment(0, from)
	d.setMoment(1, to)
	d.ready = true
	d.selectionChanged()
	pSetTimer.Call(hwnd, 1, 200, 0)
	pShowWindow.Call(hwnd, 5)
	pSetForeground.Call(hwnd)
	pSetFocus.Call(d.controls[recFromDate])
}

func warningColor() uintptr {
	if desktop != nil && desktop.dark {
		return yellow
	}
	return rgb(155, 105, 32)
}
