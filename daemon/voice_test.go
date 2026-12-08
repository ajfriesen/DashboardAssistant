package main

import (
	"bufio"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeVoiceAgent stands in for da-voice-agent: a Wyoming socket that echoes
// what it is sent, back with an "agent:" prefix, and a control socket that
// records commands and streams states for "watch".
type fakeVoiceAgent struct {
	t       *testing.T
	wyoming net.Listener
	control net.Listener

	mu       sync.Mutex
	commands []string
	conns    []net.Conn
	watchers []net.Conn
}

// shortTempDir is a temp dir short enough for a Unix socket path (108 bytes).
func shortTempDir(t *testing.T) string {
	t.Helper()
	base := os.TempDir()
	if len(base) > 60 {
		base = "/tmp"
	}
	dir, err := os.MkdirTemp(base, "dav")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func startFakeVoiceAgent(t *testing.T, dir string) *fakeVoiceAgent {
	t.Helper()
	a := &fakeVoiceAgent{t: t}
	var err error
	if a.wyoming, err = net.Listen("unix", filepath.Join(dir, "wyoming.sock")); err != nil {
		t.Fatal(err)
	}
	if a.control, err = net.Listen("unix", filepath.Join(dir, "control.sock")); err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := a.wyoming.Accept()
			if err != nil {
				return
			}
			a.mu.Lock()
			a.conns = append(a.conns, c)
			a.mu.Unlock()
			go func() {
				sc := bufio.NewScanner(c)
				sc.Buffer(nil, 1<<20)
				for sc.Scan() {
					fmt.Fprintf(c, "agent:%s\n", sc.Text())
				}
			}()
		}
	}()
	go func() {
		for {
			c, err := a.control.Accept()
			if err != nil {
				return
			}
			go func() {
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					line := sc.Text()
					a.mu.Lock()
					a.commands = append(a.commands, line)
					if line == "watch" {
						a.watchers = append(a.watchers, c)
						a.mu.Unlock()
						fmt.Fprintln(c, "state idle")
						continue
					}
					a.mu.Unlock()
					fmt.Fprintln(c, "ok")
				}
			}()
		}
	}()
	t.Cleanup(a.stop)
	return a
}

// stop is the agent's unit stopping: both sockets and every connection go.
func (a *fakeVoiceAgent) stop() {
	a.wyoming.Close()
	a.control.Close()
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, c := range append(a.conns, a.watchers...) {
		c.Close()
	}
}

func (a *fakeVoiceAgent) sendState(s string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, c := range a.watchers {
		fmt.Fprintf(c, "state %s\n", s)
	}
}

func (a *fakeVoiceAgent) sawCommand(cmd string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, c := range a.commands {
		if c == cmd {
			return true
		}
	}
	return false
}

type fakeUnit struct {
	mu         sync.Mutex
	active     bool
	failed     bool
	refuseStop bool // systemd says no to a stop, and the unit keeps running
	calls      []bool
}

func (u *fakeUnit) set(on bool) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.calls = append(u.calls, on)
	if !on && u.refuseStop {
		return errors.New("access denied")
	}
	u.active = on
	return nil
}

func (u *fakeUnit) state() (string, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	switch {
	case u.failed:
		return "failed", nil
	case u.active:
		return "active", nil
	}
	return "inactive", nil
}

const testVoiceWakeWords = `[
  {"id": "okay_nabu", "phrase": "Okay Nabu", "languages": ["en"]},
  {"id": "alexa", "phrase": "Alexa", "languages": ["en"]}
]`

// licensedTo is a license check that says what lic says.
func licensedTo(lic *atomic.Bool) func() bool { return lic.Load }

// licensed is a license check that always says yes.
func licensed() bool { return true }

// newTestVoice is a Voice on a build that ships it, licensed, with temp state,
// the agent's sockets in dir and a fake systemd unit.
func newTestVoice(t *testing.T) (*Voice, *fakeUnit, string) {
	t.Helper()
	return newTestVoiceLicensed(t, licensed)
}

// newTestVoiceLicensed is newTestVoice with the license check up to licensed.
func newTestVoiceLicensed(t *testing.T, licensed func() bool) (*Voice, *fakeUnit, string) {
	t.Helper()
	tempState(t)
	dir := shortTempDir(t)
	words := filepath.Join(dir, "wake-words.json")
	if err := os.WriteFile(words, []byte(testVoiceWakeWords), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DASHBOARD_ASSISTANT_VOICE", "1")
	t.Setenv("DASHBOARD_ASSISTANT_VOICE_WAKE_WORDS", words)
	t.Setenv("DASHBOARD_ASSISTANT_VOICE_DEFAULT_WAKE_WORD", "okay_nabu")
	t.Setenv("DASHBOARD_ASSISTANT_VOICE_SOCKET", filepath.Join(dir, "wyoming.sock"))
	t.Setenv("DASHBOARD_ASSISTANT_VOICE_CONTROL", filepath.Join(dir, "control.sock"))
	u := &fakeUnit{}
	v := newVoice(u.set, u.state, licensed)
	return v, u, dir
}

// voiceHub is a whole hub, built as main does, so handlers can answer with
// the snapshot.
func voiceHub(v *Voice) *HAHub {
	h := NewHAHub("tok", NewDisplay(), NewPages(), NewActivity(), NewUpdateChecker(), NewZoom(), NewTheme(), NewRotation(), NewSendspin())
	h.SetScreensaver(NewScreensaver())
	h.SetVNC(NewVNC())
	h.SetRegion(NewRegion())
	h.SetBar(NewBar())
	h.SetAudio(NewAudio())
	h.SetVoice(v)
	return h
}

// voicePost sends the settings over TLS, as the integration does.
func voicePost(h *HAHub, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/ha/voice", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.TLS = &tls.ConnectionState{}
	rec := httptest.NewRecorder()
	h.routes().ServeHTTP(rec, req)
	return rec
}

func voiceSection(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var snap map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("decode snapshot: %v (%s)", err, rec.Body)
	}
	v, _ := snap["voice"].(map[string]any)
	if v == nil {
		t.Fatalf("snapshot has no voice section: %s", rec.Body)
	}
	return v
}

func TestVoiceIsOffByDefault(t *testing.T) {
	v, u, _ := newTestVoice(t)
	if v.On() {
		t.Fatal("a fresh device has the voice assistant on")
	}
	v.Reconcile()
	if len(u.calls) != 1 || u.calls[0] {
		t.Fatalf("Reconcile on a fresh device: unit calls %v, want one stop", u.calls)
	}
	s := v.Snapshot()
	if s.State != "off" || s.WakeWord != "okay_nabu" || s.Sensitivity != 0 || len(s.WakeWords) != 2 {
		t.Fatalf("snapshot %+v", s)
	}
}

func TestVoiceOnlyOnBuildsThatShipIt(t *testing.T) {
	tempState(t)
	t.Setenv("DASHBOARD_ASSISTANT_VOICE", "")
	v := NewVoice(licensed)
	h := voiceHub(v)
	if h.snapshot().Voice != nil {
		t.Fatal("a build without voice has a voice section")
	}
	if rec := voicePost(h, "tok", `{"on": true}`); rec.Code != http.StatusNotFound {
		t.Fatalf("POST /api/ha/voice = %d, want 404", rec.Code)
	}
}

func TestVoiceSettingsNeedTheToken(t *testing.T) {
	v, u, _ := newTestVoice(t)
	h := voiceHub(v)
	if rec := voicePost(h, "wrong", `{"on": true}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("POST with a wrong token = %d, want 401", rec.Code)
	}
	if len(u.calls) != 0 || v.On() {
		t.Fatal("an unauthenticated request switched the voice assistant")
	}
}

func TestVoiceSwitchStartsTheAgentAndIsKept(t *testing.T) {
	v, u, _ := newTestVoice(t)
	h := voiceHub(v)
	rec := voicePost(h, "tok", `{"on": true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}
	if got := voiceSection(t, rec); got["on"] != true || got["state"] != "idle" {
		t.Fatalf("voice section %v", got)
	}
	if len(u.calls) != 1 || !u.calls[0] {
		t.Fatalf("unit calls %v, want one start", u.calls)
	}
	if !NewVoice(licensed).On() {
		t.Fatal("the choice did not survive a restart")
	}
}

func TestVoiceSettingsChangeWhileOff(t *testing.T) {
	v, u, _ := newTestVoice(t)
	h := voiceHub(v)
	rec := voicePost(h, "tok", `{"wake_word": "alexa", "sensitivity": -0.1}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}
	if got := voiceSection(t, rec); got["wake_word"] != "alexa" || got["sensitivity"] != -0.1 || got["on"] != false {
		t.Fatalf("voice section %v", got)
	}
	if len(u.calls) != 0 {
		t.Fatalf("changing a setting while off touched the unit: %v", u.calls)
	}
	env, err := os.ReadFile(voiceEnvFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(env) != "DA_VOICE_WAKE_WORD=alexa\nDA_VOICE_SENSITIVITY=-0.1\n" {
		t.Fatalf("agent settings %q", env)
	}
	again := NewVoice(licensed)
	if again.Snapshot().WakeWord != "alexa" || again.Snapshot().Sensitivity != -0.1 {
		t.Fatal("the settings did not survive a restart")
	}
}

func TestVoiceRefusesWhatTheDeviceCannotDo(t *testing.T) {
	v, _, _ := newTestVoice(t)
	h := voiceHub(v)
	for _, body := range []string{`{"wake_word": "hey_siri"}`, `{"sensitivity": 0.6}`, `{"sensitivity": -0.51}`, `{}`} {
		if rec := voicePost(h, "tok", body); rec.Code != http.StatusBadRequest {
			t.Errorf("POST %s = %d, want 400", body, rec.Code)
		}
	}
	if s := v.Snapshot(); s.WakeWord != "okay_nabu" || s.Sensitivity != 0 {
		t.Fatalf("a refused request changed the settings: %+v", s)
	}
}

func TestVoiceSettingsReachTheRunningAgent(t *testing.T) {
	v, _, dir := newTestVoice(t)
	agent := startFakeVoiceAgent(t, dir)
	h := voiceHub(v)
	voicePost(h, "tok", `{"on": true}`)
	voicePost(h, "tok", `{"wake_word": "alexa"}`)
	voicePost(h, "tok", `{"sensitivity": 0.05}`)
	waitFor(t, "wake-word command", func() bool { return agent.sawCommand("wake-word alexa") })
	waitFor(t, "sensitivity command", func() bool { return agent.sawCommand("sensitivity 0.05") })
}

func TestVoiceStateFollowsTheAgent(t *testing.T) {
	v, _, dir := newTestVoice(t)
	agent := startFakeVoiceAgent(t, dir)
	woke := make(chan struct{}, 1)
	v.SetOnListening(func() { woke <- struct{}{} })
	go v.Watch()
	if err := v.Set(true); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "watch", func() bool { return agent.sawCommand("watch") })

	agent.sendState("listening")
	waitFor(t, "listening", func() bool { return v.Snapshot().State == "listening" })
	select {
	case <-woke:
	case <-time.After(2 * time.Second):
		t.Fatal("listening did not wake the display")
	}
	agent.sendState("responding")
	waitFor(t, "responding", func() bool { return v.Snapshot().State == "responding" })
}

func TestVoiceStateIsErrorWhenTheUnitFailed(t *testing.T) {
	v, u, _ := newTestVoice(t)
	v.Set(true)
	u.mu.Lock()
	u.failed = true
	u.mu.Unlock()
	if s := v.Snapshot().State; s != "error" {
		t.Fatalf("state %q with a failed unit, want error", s)
	}
}

func TestVoiceSwitchedOffByAFactoryReset(t *testing.T) {
	v, _, _ := newTestVoice(t)
	v.Set(true)
	v.SetWakeWord("alexa")
	if err := clearProvisioningState(); err != nil {
		t.Fatal(err)
	}
	if s := NewVoice(licensed).Snapshot(); s.On || s.WakeWord != "okay_nabu" {
		t.Fatalf("after a factory reset: %+v", s)
	}
	if _, err := os.Stat(voiceEnvFile); !os.IsNotExist(err) {
		t.Fatal("the agent's settings survived a factory reset")
	}
}

func TestInfoReportsVoice(t *testing.T) {
	v, _, _ := newTestVoice(t)
	h := voiceHub(v)
	req := httptest.NewRequest(http.MethodGet, "/api/ha/info", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	h.routes().ServeHTTP(rec, req)
	var info map[string]any
	json.Unmarshal(rec.Body.Bytes(), &info)
	if info["has_voice"] != true {
		t.Fatalf("info %s", rec.Body)
	}
}

// --- the tunnel

// tunnelServer serves the hub over TLS, as the device API does.
func tunnelServer(t *testing.T, h *HAHub) string {
	t.Helper()
	srv := httptest.NewTLSServer(h.routes())
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().String()
}

// openTunnel sends the upgrade request and returns the connection, the status
// code and the response headers.
func openTunnel(t *testing.T, addr, token string, upgrade bool) (*tls.Conn, *bufio.Reader, int, http.Header) {
	t.Helper()
	conn, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	req := "GET /api/ha/voice HTTP/1.1\r\nHost: device\r\nAuthorization: Bearer " + token + "\r\n"
	if upgrade {
		req += "Connection: Upgrade\r\nUpgrade: wyoming\r\n"
	}
	conn.Write([]byte(req + "\r\n"))
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	r := bufio.NewReader(conn)
	resp, err := http.ReadResponse(r, nil)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	conn.SetReadDeadline(time.Time{})
	return conn, r, resp.StatusCode, resp.Header
}

func TestVoiceTunnelNeedsTheToken(t *testing.T) {
	v, _, dir := newTestVoice(t)
	startFakeVoiceAgent(t, dir)
	v.Set(true)
	if _, _, code, _ := openTunnel(t, tunnelServer(t, voiceHub(v)), "wrong", true); code != http.StatusUnauthorized {
		t.Fatalf("tunnel with a wrong token = %d, want 401", code)
	}
}

func TestVoiceTunnelNeedsTheUpgrade(t *testing.T) {
	v, _, dir := newTestVoice(t)
	startFakeVoiceAgent(t, dir)
	v.Set(true)
	_, _, code, hdr := openTunnel(t, tunnelServer(t, voiceHub(v)), "tok", false)
	if code != http.StatusUpgradeRequired || hdr.Get("Upgrade") != "wyoming" {
		t.Fatalf("GET without upgrade = %d %v, want 426 naming wyoming", code, hdr)
	}
}

func TestVoiceTunnelIsRefusedWhileOff(t *testing.T) {
	v, _, dir := newTestVoice(t)
	startFakeVoiceAgent(t, dir)
	if _, _, code, _ := openTunnel(t, tunnelServer(t, voiceHub(v)), "tok", true); code != http.StatusServiceUnavailable {
		t.Fatalf("tunnel while off = %d, want 503", code)
	}
}

func TestVoiceTunnelIsRefusedWithoutTheAgent(t *testing.T) {
	v, _, _ := newTestVoice(t)
	v.Set(true)
	if _, _, code, _ := openTunnel(t, tunnelServer(t, voiceHub(v)), "tok", true); code != http.StatusServiceUnavailable {
		t.Fatalf("tunnel with no agent = %d, want 503", code)
	}
}

func TestVoiceTunnelIsOnlyServedOverTLS(t *testing.T) {
	v, _, dir := newTestVoice(t)
	startFakeVoiceAgent(t, dir)
	v.Set(true)
	srv := httptest.NewServer(voiceHub(v).routes())
	t.Cleanup(srv.Close)
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/ha/voice", nil)
	req.Header.Set("Authorization", "Bearer tok")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "wyoming")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("tunnel over cleartext = %d, want 403", resp.StatusCode)
	}
}

func TestVoiceTunnelRelaysBothWays(t *testing.T) {
	v, _, dir := newTestVoice(t)
	startFakeVoiceAgent(t, dir)
	v.Set(true)
	conn, r, code, hdr := openTunnel(t, tunnelServer(t, voiceHub(v)), "tok", true)
	if code != http.StatusSwitchingProtocols || hdr.Get("Upgrade") != "wyoming" || !strings.EqualFold(hdr.Get("Connection"), "upgrade") {
		t.Fatalf("handshake = %d %v", code, hdr)
	}
	for _, msg := range []string{"hello", strings.Repeat("x", 70000)} {
		fmt.Fprintln(conn, msg)
		conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		got, err := r.ReadString('\n')
		if err != nil || got != "agent:"+msg+"\n" {
			t.Fatalf("relay: got %d bytes, %v", len(got), err)
		}
	}
}

func TestVoiceTunnelIsOneAtATime(t *testing.T) {
	v, _, dir := newTestVoice(t)
	startFakeVoiceAgent(t, dir)
	v.Set(true)
	addr := tunnelServer(t, voiceHub(v))
	first, _, code, _ := openTunnel(t, addr, "tok", true)
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("first tunnel = %d", code)
	}
	if _, _, code, _ := openTunnel(t, addr, "tok", true); code != http.StatusConflict {
		t.Fatalf("second tunnel = %d, want 409", code)
	}
	first.Close()
	waitFor(t, "the first tunnel to close", func() bool {
		c, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true})
		if err != nil {
			return false
		}
		defer c.Close()
		c.Write([]byte("GET /api/ha/voice HTTP/1.1\r\nHost: d\r\nAuthorization: Bearer tok\r\nConnection: Upgrade\r\nUpgrade: wyoming\r\n\r\n"))
		resp, err := http.ReadResponse(bufio.NewReader(c), nil)
		return err == nil && resp.StatusCode == http.StatusSwitchingProtocols
	})
}

func TestVoiceTunnelClosesWhenTheAgentGoes(t *testing.T) {
	v, _, dir := newTestVoice(t)
	agent := startFakeVoiceAgent(t, dir)
	v.Set(true)
	conn, r, code, _ := openTunnel(t, tunnelServer(t, voiceHub(v)), "tok", true)
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("handshake = %d", code)
	}
	fmt.Fprintln(conn, "ping")
	r.ReadString('\n')
	agent.stop()
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := r.ReadString('\n'); err != io.EOF {
		t.Fatalf("after the agent went: %v, want EOF", err)
	}
}

func TestVoiceSettingsAreOnlyTakenOverTLS(t *testing.T) {
	v, u, _ := newTestVoice(t)
	req := httptest.NewRequest(http.MethodPost, "/api/ha/voice", strings.NewReader(`{"on": true}`))
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	voiceHub(v).routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("switching voice on over cleartext = %d, want 403", rec.Code)
	}
	if v.On() || len(u.calls) != 0 {
		t.Fatalf("voice was switched on over cleartext (on=%v, unit calls %v)", v.On(), u.calls)
	}
}

func TestVoiceSwitchedOffClosesTheTunnelEvenIfTheUnitKeepsRunning(t *testing.T) {
	v, u, dir := newTestVoice(t)
	startFakeVoiceAgent(t, dir)
	v.Set(true)
	conn, r, code, _ := openTunnel(t, tunnelServer(t, voiceHub(v)), "tok", true)
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("handshake = %d", code)
	}
	fmt.Fprintln(conn, "ping")
	r.ReadString('\n')

	u.refuseStop = true
	if err := v.Set(false); err == nil {
		t.Fatal("Set(false) hid systemd's refusal")
	}
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := r.ReadString('\n'); err != io.EOF {
		t.Fatalf("the tunnel stayed open after voice was switched off: %v", err)
	}
	if s := v.Snapshot().State; s == "off" {
		t.Fatal("reported off while the agent is still running")
	}
}

// --- the license (licensed/license, docs/adr/0021)

func TestVoiceNeedsALicense(t *testing.T) {
	lic := &atomic.Bool{}
	v, u, _ := newTestVoiceLicensed(t, licensedTo(lic))
	h := voiceHub(v)
	rec := voicePost(h, "tok", `{"on": true}`)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "license") {
		t.Fatalf("POST on without a license = %d %s, want 403 about the license", rec.Code, rec.Body)
	}
	if len(u.calls) != 0 || v.On() {
		t.Fatalf("switched on without a license: on=%v unit calls %v", v.On(), u.calls)
	}
	if got := v.Snapshot(); got.Licensed {
		t.Fatalf("snapshot says licensed: %+v", got)
	}
	// The settings that do not record anything can still be made, so a
	// device is ready when the license comes.
	if rec := voicePost(h, "tok", `{"wake_word": "alexa"}`); rec.Code != http.StatusOK {
		t.Fatalf("POST wake_word without a license = %d %s", rec.Code, rec.Body)
	}
}

func TestVoiceStopsWhenTheLicenseGoesAndComesBackWithIt(t *testing.T) {
	lic := &atomic.Bool{}
	lic.Store(true)
	v, u, _ := newTestVoiceLicensed(t, licensedTo(lic))
	if err := v.Set(true); err != nil {
		t.Fatal(err)
	}
	lic.Store(false)
	v.LicenseChanged()
	if u.active {
		t.Fatal("the agent kept running after the license went")
	}
	if s := v.Snapshot(); s.State != "unlicensed" || !s.On || s.Licensed {
		t.Fatalf("snapshot after the license went: %+v", s)
	}
	if _, code, err := v.OpenTunnel(); err == nil || code != http.StatusForbidden {
		t.Fatalf("tunnel without a license: code %d err %v, want 403", code, err)
	}
	lic.Store(true)
	v.LicenseChanged()
	if !u.active {
		t.Fatal("the agent did not come back with the license")
	}
}

func TestVoiceIsNotStartedAtBootWithoutALicense(t *testing.T) {
	lic := &atomic.Bool{}
	lic.Store(true)
	v, u, _ := newTestVoiceLicensed(t, licensedTo(lic))
	if err := v.Set(true); err != nil {
		t.Fatal(err)
	}
	lic.Store(false)
	v.Reconcile()
	if last := u.calls[len(u.calls)-1]; last || u.active {
		t.Fatalf("Reconcile without a license: unit calls %v, want a stop last", u.calls)
	}
}
