package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func pcm(v ...float32) []byte {
	b := make([]byte, len(v)*4)
	for i, x := range v {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(x))
	}
	return b
}
func readSample(b []byte, i int) float32 {
	return math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
}
func closeTo(a, b, tolerance float64) bool { return math.Abs(a-b) < tolerance }

func TestPCMLevelsGainAndClipping(t *testing.T) {
	b := pcm(.25, -.125, .25, -.125)
	in, out, clipped := processPCM(b, 6.020599913)
	if clipped || !closeTo(in.Left, -12.0412, .01) || !closeTo(in.Right, -18.0618, .01) ||
		!closeTo(out.Left, -6.0206, .01) || !closeTo(out.Right, -12.0412, .01) ||
		!closeTo(float64(readSample(b, 0)), .5, 1e-6) {
		t.Fatalf("incorrect input or output: %+v %+v clip=%v", in, out, clipped)
	}
	b = pcm(.9, -.9)
	in, out, clipped = processPCM(b, 6)
	if !clipped || in.Left >= 0 || out.PeakLeft != 0 || readSample(b, 0) != 1 || readSample(b, 1) != -1 {
		t.Fatal("clipping was not detected and saturated")
	}
	b = pcm(0, 0)
	in, out, clipped = processPCM(b, 0)
	if in != silentLevel() || out != silentLevel() || clipped {
		t.Fatal("silence level differs")
	}
}

func waitUntil(t *testing.T, limit time.Duration, condition func() bool) {
	t.Helper()
	until := time.Now().Add(limit)
	for time.Now().Before(until) {
		if condition() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("timed out waiting for expected state")
}

func TestMonitorLiveGain(t *testing.T) {
	f, e := exec.LookPath("ffmpeg")
	if e != nil {
		t.Skip("ffmpeg unavailable")
	}
	c := newController(f, "", "")
	d := Device{ID: "test:tone", Driver: "test", Input: "tone"}
	c.devices = []Device{d}
	if e = c.start(d.ID, "stream", "icecast://localhost:1/test"); e == nil {
		t.Fatal("test tone may not broadcast in production")
	}
	if e = c.start(d.ID, "monitor", ""); e != nil {
		t.Fatal(e)
	}
	defer c.stop()
	waitUntil(t, 5*time.Second, func() bool { return c.status().Input.Left > -45 })
	before := c.status()
	if e = c.setGain(6); e != nil {
		t.Fatal(e)
	}
	waitUntil(t, 3*time.Second, func() bool {
		s := c.status()
		return s.Input.Left > -50 && closeTo(s.Output.Left-s.Input.Left, 6, .1) && s.Running
	})
	if before.Connected || c.status().Connected {
		t.Fatal("monitor mode must never broadcast")
	}
	c.stop()
	waitUntil(t, 5*time.Second, func() bool { return !c.status().Running })
	if c.status().Input != silentLevel() {
		t.Fatal("meters not cleared")
	}
}

func TestIcecastLocalStream(t *testing.T) {
	f, e := exec.LookPath("ffmpeg")
	if e != nil {
		t.Skip("ffmpeg unavailable")
	}
	listener, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Skipf("loopback unavailable: %v", e)
	}
	var count atomic.Int64
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PUT" && r.Method != "SOURCE" {
			t.Errorf("method: %s", r.Method)
		}
		if r.Header.Get("Content-Type") != "audio/mpeg" {
			t.Errorf("content type: %s", r.Header.Get("Content-Type"))
		}
		user, password, ok := r.BasicAuth()
		if !ok || user != "source" || password != "testpass" {
			t.Error("expected Icecast source credentials")
		}
		buf := make([]byte, 512)
		for {
			n, err := r.Body.Read(buf)
			count.Add(int64(n))
			if err != nil {
				break
			}
		}
		w.WriteHeader(200)
	})}
	go server.Serve(listener)
	defer server.Close()
	destination := "icecast://source:testpass@" + listener.Addr().String() + "/local-test"
	c := newController(f, destination, "")
	ctx, cancel := context.WithCancel(context.Background())
	s := &Session{cancel: cancel, done: make(chan struct{})}
	c.session = s
	c.state.Running = true
	c.state.Mode = "stream"
	go c.run(ctx, s, Device{ID: "test:tone", Driver: "test", Input: "tone"}, "stream", f, destination)
	defer cancel()
	waitUntil(t, 10*time.Second, func() bool { return count.Load() > 4000 && c.status().Connected })
	if e := c.setGain(3); e != nil {
		t.Fatal(e)
	}
	waitUntil(t, 3*time.Second, func() bool {
		s := c.status()
		return s.Connected && s.Input.Left > -50 && closeTo(s.Output.Left-s.Input.Left, 3, .1)
	})
	c.stop()
	waitUntil(t, 5*time.Second, func() bool { return !c.status().Running })
}

func TestLocalAPI(t *testing.T) {
	c := newController("ffmpeg", "", "")
	h := createHandler(c, "secret-token", nil)
	request := func(method, path, body, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:1234"+path, strings.NewReader(body))
		r.Header.Set("X-Radio-Token", token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := request("GET", "/api/status", "", ""); w.Code != 403 {
		t.Fatal("unprotected API")
	}
	if w := request("GET", "/", "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "secret-token") {
		t.Fatal("UI not served")
	}
	w := request("POST", "/api/gain", `{"gain":3.5}`, "secret-token")
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	var status Status
	if e := json.Unmarshal(w.Body.Bytes(), &status); e != nil || status.Gain != 3.5 {
		t.Fatalf("unexpected gain: %+v", status)
	}
	if w = request("POST", "/api/gain", `{"gain":100}`, "secret-token"); w.Code != 400 {
		t.Fatal("invalid gain accepted")
	}
	if w = request("GET", "/app.js", "", ""); w.Code != 200 {
		t.Fatal("JS not served")
	}
	r := httptest.NewRequest("GET", "http://attacker.example:1234/", nil)
	ww := httptest.NewRecorder()
	h.ServeHTTP(ww, r)
	if ww.Code != 403 {
		t.Fatal("nonlocal host accepted")
	}
}

func TestRedaction(t *testing.T) {
	var b tailBuffer
	_, _ = io.WriteString(&b, "Error connecting icecast://source:testpass@example.net:8000/live")
	s := b.summary("icecast://source:testpass@example.net:8000/live")
	if strings.Contains(s, "testpass") || strings.Contains(s, "example.net") {
		t.Fatal("destination exposed")
	}
}

func TestSavedPreferences(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	c := newController("ffmpeg", "icecast://source:private@host:8000/live", "")
	c.initPreferences(p)
	c.devices = []Device{{ID: "pulse:usb", Driver: "pulse", Name: "USB Audio", Input: "usb"}, {ID: "test:tone", Driver: "test"}}
	if err := c.selectDevice("pulse:usb"); err != nil {
		t.Fatal(err)
	}
	for _, gain := range []float64{0, 3.5, 9, 6} {
		if err := c.setGain(gain); err != nil {
			t.Fatal(err)
		}
	}
	c2 := newController("ffmpeg", "", "")
	c2.initPreferences(p)
	if s := c2.status(); s.Gain != 6 || s.PreferredDevice != "pulse:usb" || s.AutoStart {
		t.Fatalf("settings not restored: %+v", s)
	}
	in, out, _ := processPCM(pcm(.1, .1), c2.status().Gain)
	if !closeTo(out.Left-in.Left, 6, .01) {
		t.Fatalf("Restored gain must be applied to captured audio: %+v %+v", in, out)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "private") || strings.Contains(string(b), "icecast://") {
		t.Fatal("credentials must not be persisted")
	}
}
func TestAutoStopBeforeAttempt(t *testing.T) {
	c := newController("ffmpeg", "icecast://source:test@localhost/live", "")
	c.state.AutoStart = true
	c.state.AutoConfigured = true
	c.prefs.DeviceID = "dshow:audio=USB"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.beginAuto(ctx)
	if !c.status().AutoActive {
		t.Fatal("automatic retry not armed")
	}
	c.stop()
	if s := c.status(); s.AutoActive || s.Running {
		t.Fatal("manual stop failed to cancel automatic startup")
	}
}
func TestAutoRejectsTestSource(t *testing.T) {
	c := newController("ffmpeg", "icecast://host/live", "")
	c.state.AutoStart = true
	c.state.AutoConfigured = true
	c.prefs.DeviceID = "test:tone"
	c.beginAuto(context.Background())
	if c.status().AutoActive {
		t.Fatal("synthetic source must never automatically broadcast")
	}
}

func TestAutoLaunchAttemptsImmediately(t *testing.T) {
	c := newController("ffmpeg", "icecast://source:test@localhost/live", "")
	c.state.AutoStart = true
	c.state.AutoConfigured = true
	c.prefs.DeviceID = "dshow:audio=USB"
	c.prefs.Gain = 6
	c.state.Gain = 6
	attempt := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer c.stop()
	// No devices are supplied, so no actual capture or network transmission
	// is started. This tests the automatic scheduler without FFmpeg or Icecast.
	c.beginAutoWith(ctx, func() []Device { attempt <- struct{}{}; return nil }, false)
	select {
	case <-attempt:
		if c.status().Gain != 6 {
			t.Fatal("automatic startup must retain the saved gain")
		}
	case <-time.After(time.Second):
		t.Fatal("automatic startup did not try immediately")
	}
}

func TestAutoLaunchRequiresOptIn(t *testing.T) {
	c := newController("ffmpeg", "icecast://source:test@localhost/live", "")
	c.state.AutoConfigured = true
	c.prefs.DeviceID = "dshow:audio=USB"
	attempt := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.beginAutoWith(ctx, func() []Device { attempt <- struct{}{}; return nil }, false)
	if c.status().AutoActive {
		t.Fatal("automatic startup must be disabled without opt-in")
	}
	select {
	case <-attempt:
		t.Fatal("unexpected start without opt-in")
	default:
	}
}

func TestWindowsLaunchStartsWithoutLoginOptIn(t *testing.T) {
	c := newController("ffmpeg", "icecast://source:test@localhost/live", "")
	c.state.AutoConfigured = true
	c.prefs.DeviceID = "dshow:audio=USB"
	c.state.Gain = 6
	attempt := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer c.stop()
	// The Windows login checkbox is off, but opening the app must still try.
	c.beginAutoWith(ctx, func() []Device { attempt <- struct{}{}; return nil }, true)
	select {
	case <-attempt:
	case <-time.After(time.Second):
		t.Fatal("opening Windows app did not start immediately")
	}
	if !c.status().AutoActive {
		t.Fatal("automatic launch was not armed")
	}
	if c.status().AutoStart {
		t.Fatal("opening the app must not register Windows login automatically")
	}
	c.stop()
	if c.status().AutoActive {
		t.Fatal("stop must cancel automatic reconnection until next open")
	}
}
