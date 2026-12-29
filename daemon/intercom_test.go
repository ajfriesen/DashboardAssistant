package main

import (
	"bufio"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dashboard-assistant-licensed/intercom"
)

// fakeIntercomAgent stands in for da-intercom-agent's control socket: it
// records commands, answers them with replies[cmd] (default "ok"), and
// streams states to "watch".
type fakeIntercomAgent struct {
	t       *testing.T
	control net.Listener

	mu       sync.Mutex
	commands []string
	replies  map[string]string
	watchers []net.Conn
}

func startFakeIntercomAgent(t *testing.T, dir string) *fakeIntercomAgent {
	t.Helper()
	a := &fakeIntercomAgent{t: t, replies: map[string]string{}}
	var err error
	if a.control, err = net.Listen("unix", filepath.Join(dir, "intercom.sock")); err != nil {
		t.Fatal(err)
	}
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
						fmt.Fprintln(c, `{"state":"unregistered","caller":""}`)
						continue
					}
					reply := a.replies[line]
					a.mu.Unlock()
					if reply == "" {
						reply = "ok"
					}
					fmt.Fprintln(c, reply)
				}
			}()
		}
	}()
	t.Cleanup(a.stop)
	return a
}

func (a *fakeIntercomAgent) stop() {
	a.control.Close()
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, c := range a.watchers {
		c.Close()
	}
}

// send streams a state of a call from the door station: a ring.
func (a *fakeIntercomAgent) send(state, caller string) {
	ring := state == "ringing" || state == "in_call"
	number := ""
	if ring {
		number = "100"
	}
	a.sendLine(map[string]any{"state": state, "caller": caller, "number": number, "ring": ring})
}

// sendCall streams a state of a call from anyone but the door station.
func (a *fakeIntercomAgent) sendCall(state, caller, number string) {
	a.sendLine(map[string]any{"state": state, "caller": caller, "number": number, "ring": false})
}

// sendOutgoing streams a state of an outgoing call the device placed.
func (a *fakeIntercomAgent) sendOutgoing(state, number string) {
	a.sendLine(map[string]any{"state": state, "caller": number, "number": number, "ring": false, "outgoing": true})
}

func (a *fakeIntercomAgent) sendLine(line map[string]any) {
	a.mu.Lock()
	defer a.mu.Unlock()
	b, _ := json.Marshal(line)
	for _, c := range a.watchers {
		fmt.Fprintf(c, "%s\n", b)
	}
}

func (a *fakeIntercomAgent) watching() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.watchers) > 0
}

func (a *fakeIntercomAgent) sawCommand(cmd string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, c := range a.commands {
		if c == cmd {
			return true
		}
	}
	return false
}

// newTestIntercom is an Intercom on a build that ships it, with temp state,
// the agent's control socket in dir and a fake systemd unit.
func newTestIntercom(t *testing.T, licensed func() bool) (*Intercom, *fakeUnit, string) {
	t.Helper()
	tempState(t)
	dir := shortTempDir(t)
	t.Setenv("DASHBOARD_ASSISTANT_INTERCOM", "1")
	t.Setenv("DASHBOARD_ASSISTANT_INTERCOM_CONTROL", filepath.Join(dir, "intercom.sock"))
	u := &fakeUnit{}
	return newIntercom(u.set, u.state, licensed), u, dir
}

// intercomHub is a whole hub, built as main does, so handlers can answer
// with the snapshot.
func intercomHub(ic *Intercom) *HAHub {
	h := NewHAHub("tok", NewDisplay(), NewPages(), NewActivity(), NewUpdateChecker(), NewZoom(), NewTheme(), NewRotation(), NewSendspin())
	h.SetScreensaver(NewScreensaver())
	h.SetVNC(NewVNC())
	h.SetRegion(NewRegion())
	h.SetBar(NewBar())
	h.SetAudio(NewAudio())
	h.SetIntercom(ic)
	return h
}

func intercomPost(h *HAHub, path, body string, overTLS bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer tok")
	if overTLS {
		req.TLS = &tls.ConnectionState{}
	}
	rec := httptest.NewRecorder()
	h.routes().ServeHTTP(rec, req)
	return rec
}

func intercomSection(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var snap map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("decode snapshot: %v (%s)", err, rec.Body)
	}
	s, _ := snap["intercom"].(map[string]any)
	if s == nil {
		t.Fatalf("snapshot has no intercom section: %s", rec.Body)
	}
	return s
}

const testAccountJSON = `{"registrar": "fritz.box", "username": "dashboard-kitchen", "password": "s3cret!", "door_code": "1234#", "door_station": "**11"}`

func TestIntercomIsOffByDefault(t *testing.T) {
	ic, u, _ := newTestIntercom(t, licensed)
	ic.Reconcile()
	if len(u.calls) != 1 || u.calls[0] {
		t.Fatalf("Reconcile on a fresh device: unit calls %v, want one stop", u.calls)
	}
	s := ic.Snapshot()
	if s.On || s.State != "off" || s.Registrar != "" || s.Rings != 0 || s.DoorCodeSet {
		t.Fatalf("snapshot %+v", s)
	}
}

func TestIntercomOnlyOnBuildsThatShipIt(t *testing.T) {
	tempState(t)
	t.Setenv("DASHBOARD_ASSISTANT_INTERCOM", "")
	h := intercomHub(NewIntercom(licensed))
	if h.snapshot().Intercom != nil {
		t.Fatal("a build without the intercom has an intercom section")
	}
	if rec := intercomPost(h, "/api/ha/intercom", `{"on": true}`, true); rec.Code != http.StatusNotFound {
		t.Fatalf("POST /api/ha/intercom = %d, want 404", rec.Code)
	}
	if rec := intercomPost(h, "/api/ha/intercom/call", `{"action": "answer"}`, true); rec.Code != http.StatusNotFound {
		t.Fatalf("POST /api/ha/intercom/call = %d, want 404", rec.Code)
	}
}

// Whoever could set the account or answer a call over the cleartext listener
// could have read the token off the wire, and could then listen in.
func TestIntercomIsOnlySetOverTLS(t *testing.T) {
	ic, u, _ := newTestIntercom(t, licensed)
	h := intercomHub(ic)
	for path, body := range map[string]string{
		"/api/ha/intercom":      testAccountJSON,
		"/api/ha/intercom/call": `{"action": "answer"}`,
	} {
		if rec := intercomPost(h, path, body, false); rec.Code != http.StatusForbidden {
			t.Fatalf("%s over cleartext = %d, want 403", path, rec.Code)
		}
	}
	if len(u.calls) != 0 || ic.Snapshot().Registrar != "" {
		t.Fatal("a cleartext request changed something")
	}
}

func TestIntercomNeedsTheToken(t *testing.T) {
	ic, u, _ := newTestIntercom(t, licensed)
	h := intercomHub(ic)
	req := httptest.NewRequest(http.MethodPost, "/api/ha/intercom", strings.NewReader(`{"on": true}`))
	req.Header.Set("Authorization", "Bearer wrong")
	req.TLS = &tls.ConnectionState{}
	rec := httptest.NewRecorder()
	h.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || len(u.calls) != 0 {
		t.Fatalf("POST with a wrong token = %d, unit calls %v", rec.Code, u.calls)
	}
}

func TestIntercomNeedsALicenseToSwitchOn(t *testing.T) {
	ic, u, _ := newTestIntercom(t, nil)
	h := intercomHub(ic)
	if rec := intercomPost(h, "/api/ha/intercom", `{"on": true}`, true); rec.Code != http.StatusForbidden {
		t.Fatalf("switching on without a license = %d, want 403", rec.Code)
	}
	if ic.On() || len(u.calls) != 0 {
		t.Fatal("switched on without a license")
	}
	// The account can be set without one, as voice's settings can.
	if rec := intercomPost(h, "/api/ha/intercom", testAccountJSON, true); rec.Code != http.StatusOK {
		t.Fatalf("setting the account without a license = %d %s", rec.Code, rec.Body)
	}
}

func TestIntercomStartsOnlyOnceSetUp(t *testing.T) {
	ic, u, _ := newTestIntercom(t, licensed)
	h := intercomHub(ic)
	rec := intercomPost(h, "/api/ha/intercom", `{"on": true}`, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}
	if got := intercomSection(t, rec); got["on"] != true || got["state"] != "unconfigured" {
		t.Fatalf("on without an account: %v", got)
	}
	if len(u.calls) != 1 || u.calls[0] {
		t.Fatalf("unit calls %v, want it kept stopped without an account", u.calls)
	}

	rec = intercomPost(h, "/api/ha/intercom", testAccountJSON, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}
	got := intercomSection(t, rec)
	if got["state"] != "unregistered" || got["registrar"] != "fritz.box" || got["username"] != "dashboard-kitchen" || got["door_code_set"] != true {
		t.Fatalf("set up: %v", got)
	}
	if u.calls[len(u.calls)-1] != true {
		t.Fatalf("unit calls %v, want a start once set up", u.calls)
	}
	// The password and the door code never leave the device.
	if strings.Contains(rec.Body.String(), "s3cret") || strings.Contains(rec.Body.String(), "1234#") {
		t.Fatalf("the snapshot carries a secret: %s", rec.Body)
	}
}

func TestIntercomSettingsAreKeptAndPrivate(t *testing.T) {
	ic, _, _ := newTestIntercom(t, licensed)
	h := intercomHub(ic)
	intercomPost(h, "/api/ha/intercom", `{"on": true}`, true)
	intercomPost(h, "/api/ha/intercom", testAccountJSON, true)

	again := NewIntercom(licensed).Snapshot()
	if !again.On || again.Registrar != "fritz.box" || again.Username != "dashboard-kitchen" || !again.DoorCodeSet || again.DoorStation != "**11" {
		t.Fatalf("after a restart: %+v", again)
	}
	for _, f := range []string{intercomFile, intercomEnvFile} {
		fi, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("%s is %v, want 0600: it holds the SIP password", filepath.Base(f), fi.Mode().Perm())
		}
	}
	env, _ := os.ReadFile(intercomEnvFile)
	for _, want := range []string{
		"DA_INTERCOM_REGISTRAR='fritz.box'",
		"DA_INTERCOM_USERNAME='dashboard-kitchen'",
		"DA_INTERCOM_PASSWORD='s3cret!'",
		"DA_INTERCOM_DOOR_CODE='1234#'",
		"DA_INTERCOM_DOOR_STATION='**11'",
	} {
		if !strings.Contains(string(env), want+"\n") {
			t.Errorf("the agent's environment lacks %s:\n%s", want, env)
		}
	}
	// Sending a field empty clears it; leaving it out keeps it.
	intercomPost(h, "/api/ha/intercom", `{"door_code": ""}`, true)
	if s := ic.Snapshot(); s.DoorCodeSet || s.Registrar != "fritz.box" {
		t.Fatalf("after clearing the door code: %+v", s)
	}
}

func TestIntercomRefusesABrokenAccount(t *testing.T) {
	ic, u, _ := newTestIntercom(t, licensed)
	h := intercomHub(ic)
	for _, body := range []string{
		`{"password": "a;check_origin=no"}`,
		`{"username": "kitchen\nmodule_app x.so"}`,
		`{"registrar": "fritz box"}`,
		`{"registrar": "x@fritz.box"}`,
		`{"password": "it's"}`,
		`{"door_code": "12 34"}`,
		`{"door_station": "1 1"}`,
		`{"door_station": "11@fritz.box"}`,
		`{"door_station": "it's"}`,
		`{"door_code": "1234", "registrar": "a;b"}`,
		`{}`,
	} {
		if rec := intercomPost(h, "/api/ha/intercom", body, true); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", body, rec.Code)
		}
	}
	if s := ic.Snapshot(); s.Registrar != "" || s.DoorCodeSet || s.DoorStation != "" || len(u.calls) != 0 {
		t.Fatalf("a refused request changed something: %+v, unit calls %v", s, u.calls)
	}
}

// The agent reads the account when it starts, so a new one restarts it.
func TestIntercomRestartsTheAgentForANewAccount(t *testing.T) {
	ic, u, _ := newTestIntercom(t, licensed)
	h := intercomHub(ic)
	intercomPost(h, "/api/ha/intercom", testAccountJSON, true)
	intercomPost(h, "/api/ha/intercom", `{"on": true}`, true)
	n := len(u.calls)
	intercomPost(h, "/api/ha/intercom", `{"password": "new"}`, true)
	if got := u.calls[n:]; len(got) != 2 || got[0] || !got[1] {
		t.Fatalf("unit calls for a new password %v, want stop then start", got)
	}
	n = len(u.calls)
	intercomPost(h, "/api/ha/intercom", `{"door_station": "12"}`, true)
	if got := u.calls[n:]; len(got) != 2 || got[0] || !got[1] {
		t.Fatalf("unit calls for a new door station %v, want stop then start", got)
	}
	// While off, nothing starts.
	intercomPost(h, "/api/ha/intercom", `{"on": false}`, true)
	n = len(u.calls)
	intercomPost(h, "/api/ha/intercom", `{"password": "newer"}`, true)
	if len(u.calls) != n {
		t.Fatalf("a new password started the agent while switched off: %v", u.calls[n:])
	}
}

func TestIntercomFollowsTheAgentAndCountsRings(t *testing.T) {
	ic, _, dir := newTestIntercom(t, licensed)
	disp, displayCmds := newTestDisplay(t)
	h := intercomHub(ic)
	h.disp = disp
	intercomPost(h, "/api/ha/intercom", testAccountJSON, true)
	intercomPost(h, "/api/ha/intercom", `{"on": true}`, true)
	agent := startFakeIntercomAgent(t, dir)
	go ic.Watch()
	waitFor(t, "the daemon to watch the agent", agent.watching)

	agent.send("idle", "")
	waitFor(t, "idle", func() bool { return ic.Snapshot().State == "idle" })
	if ic.Busy() {
		t.Fatal("busy while idle")
	}

	agent.send("ringing", "Haustür")
	waitFor(t, "ringing", func() bool { return ic.Snapshot().State == "ringing" })
	if s := ic.Snapshot(); s.Caller != "Haustür" || s.Number != "100" || !s.Ring || s.Rings != 1 || s.Calls != 0 {
		t.Fatalf("ringing: %+v", s)
	}
	expectCmd(t, displayCmds, "on")
	if !ic.Busy() {
		t.Fatal("not busy while ringing: the screen saver would come back")
	}
	agent.send("in_call", "Haustür")
	waitFor(t, "in_call", func() bool { return ic.Snapshot().State == "in_call" })
	if !ic.Busy() {
		t.Fatal("not busy in a call")
	}
	agent.send("idle", "")
	agent.send("ringing", "Haustür")
	waitFor(t, "a second ring", func() bool { return ic.Snapshot().Rings == 2 })

	// The count survives a restart, so Home Assistant never sees it go back.
	// The watch keeps it just after it counts it, so wait for the file.
	waitFor(t, "the second ring to be kept", func() bool { return NewIntercom(licensed).Snapshot().Rings == 2 })
}

// A call from anyone but the door station is counted apart from the rings,
// so Home Assistant tells the two apart, and it wakes the screen as a ring
// does.
func TestIntercomCountsCallsApartFromRings(t *testing.T) {
	ic, _, dir := newTestIntercom(t, licensed)
	disp, displayCmds := newTestDisplay(t)
	h := intercomHub(ic)
	h.disp = disp
	intercomPost(h, "/api/ha/intercom", testAccountJSON, true)
	intercomPost(h, "/api/ha/intercom", `{"on": true}`, true)
	agent := startFakeIntercomAgent(t, dir)
	go ic.Watch()
	waitFor(t, "the daemon to watch the agent", agent.watching)

	agent.send("idle", "")
	waitFor(t, "idle", func() bool { return ic.Snapshot().State == "idle" })
	agent.sendCall("ringing", "Handy", "21")
	waitFor(t, "a call", func() bool { return ic.Snapshot().State == "ringing" })
	if s := ic.Snapshot(); s.Caller != "Handy" || s.Number != "21" || s.Ring || s.Calls != 1 || s.Rings != 0 {
		t.Fatalf("a call from someone else: %+v", s)
	}
	expectCmd(t, displayCmds, "on")
	if !ic.Busy() {
		t.Fatal("not busy while a call rings")
	}
	agent.sendCall("in_call", "Handy", "21")
	waitFor(t, "in_call", func() bool { return ic.Snapshot().State == "in_call" })
	agent.send("idle", "")
	waitFor(t, "idle again", func() bool { return ic.Snapshot().State == "idle" })
	if s := ic.Snapshot(); s.Caller != "" || s.Number != "" || s.Ring {
		t.Fatalf("idle still shows the call: %+v", s)
	}

	if got := NewIntercom(licensed).Snapshot(); got.Calls != 1 || got.Rings != 0 {
		t.Fatalf("after a restart: %d calls, %d rings", got.Calls, got.Rings)
	}
}

// Home Assistant sees an outgoing call (ADR 0026) as a call in progress, with
// no number, and it is neither a ring nor a call that wakes the screen.
func TestIntercomReportsAnOutgoingCallAsInACall(t *testing.T) {
	ic, _, dir := newTestIntercom(t, licensed)
	disp, displayCmds := newTestDisplay(t)
	h := intercomHub(ic)
	h.disp = disp
	intercomPost(h, "/api/ha/intercom", testAccountJSON, true)
	intercomPost(h, "/api/ha/intercom", `{"on": true}`, true)
	agent := startFakeIntercomAgent(t, dir)
	go ic.Watch()
	waitFor(t, "the daemon to watch the agent", agent.watching)

	agent.send("idle", "")
	waitFor(t, "idle", func() bool { return ic.Snapshot().State == "idle" })

	for _, state := range []string{"calling", "in_call"} {
		agent.sendOutgoing(state, "600")
		waitFor(t, state, func() bool { return ic.Snapshot().State == "in_call" && ic.Busy() })
		if s := ic.Snapshot(); s.State != "in_call" || s.Caller != "" || s.Number != "" || s.Ring || s.Rings != 0 || s.Calls != 0 {
			t.Fatalf("outgoing %s: %+v", state, s)
		}
		if !ic.Busy() {
			t.Fatalf("not busy while %s", state)
		}
	}
	agent.send("idle", "")
	waitFor(t, "idle again", func() bool { return ic.Snapshot().State == "idle" })
	if ic.Busy() {
		t.Fatal("busy after the call")
	}
	if s := ic.Snapshot(); s.Rings != 0 || s.Calls != 0 {
		t.Fatalf("counts: %+v", s)
	}

	// No display command came: the person who dialed is at the screen.
	got := make(chan string, 1)
	go func() {
		if displayCmds.Scan() {
			got <- displayCmds.Text()
		}
	}()
	select {
	case line := <-got:
		t.Fatalf("display command %q for an outgoing call", line)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestIntercomCallActionsGoToTheAgent(t *testing.T) {
	ic, _, dir := newTestIntercom(t, licensed)
	h := intercomHub(ic)
	intercomPost(h, "/api/ha/intercom", testAccountJSON, true)
	intercomPost(h, "/api/ha/intercom", `{"on": true}`, true)
	agent := startFakeIntercomAgent(t, dir)
	agent.replies["door"] = "error the call has not been answered"

	for _, action := range []string{"answer", "hangup"} {
		if rec := intercomPost(h, "/api/ha/intercom/call", `{"action": "`+action+`"}`, true); rec.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", action, rec.Code, rec.Body)
		}
		if !agent.sawCommand(action) {
			t.Fatalf("the agent was not told to %s", action)
		}
	}
	rec := intercomPost(h, "/api/ha/intercom/call", `{"action": "door"}`, true)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "not been answered") {
		t.Fatalf("door refused by the agent = %d %s, want 409 with its reason", rec.Code, rec.Body)
	}
	if rec := intercomPost(h, "/api/ha/intercom/call", `{"action": "dial"}`, true); rec.Code != http.StatusBadRequest {
		t.Fatalf("an unknown action = %d, want 400", rec.Code)
	}
}

func TestIntercomCallNeedsTheAgent(t *testing.T) {
	ic, _, _ := newTestIntercom(t, licensed)
	h := intercomHub(ic)
	if rec := intercomPost(h, "/api/ha/intercom/call", `{"action": "answer"}`, true); rec.Code != http.StatusConflict {
		t.Fatalf("answering while off = %d, want 409", rec.Code)
	}
	intercomPost(h, "/api/ha/intercom", testAccountJSON, true)
	intercomPost(h, "/api/ha/intercom", `{"on": true}`, true)
	if rec := intercomPost(h, "/api/ha/intercom/call", `{"action": "answer"}`, true); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("answering with the agent down = %d, want 503", rec.Code)
	}
}

func TestIntercomStopsWhenTheLicenseGoes(t *testing.T) {
	var lic atomic.Bool
	lic.Store(true)
	ic, u, _ := newTestIntercom(t, licensedTo(&lic))
	h := intercomHub(ic)
	intercomPost(h, "/api/ha/intercom", testAccountJSON, true)
	intercomPost(h, "/api/ha/intercom", `{"on": true}`, true)

	lic.Store(false)
	ic.LicenseChanged()
	if u.calls[len(u.calls)-1] {
		t.Fatalf("unit calls %v, want a stop when the license goes", u.calls)
	}
	if s := ic.Snapshot(); !s.On || s.State != "unlicensed" {
		t.Fatalf("without a license: %+v, want the switch kept and the state unlicensed", s)
	}
	lic.Store(true)
	ic.LicenseChanged()
	if !u.calls[len(u.calls)-1] {
		t.Fatalf("unit calls %v, want a start when the license comes back", u.calls)
	}
}

func TestIntercomShowsAFailedAgent(t *testing.T) {
	ic, u, _ := newTestIntercom(t, licensed)
	h := intercomHub(ic)
	intercomPost(h, "/api/ha/intercom", testAccountJSON, true)
	intercomPost(h, "/api/ha/intercom", `{"on": true}`, true)
	u.mu.Lock()
	u.failed = true
	u.mu.Unlock()
	if s := ic.Snapshot(); s.State != "error" {
		t.Fatalf("failed unit: %+v", s)
	}
}

func TestIntercomSwitchedOffByAFactoryReset(t *testing.T) {
	ic, _, _ := newTestIntercom(t, licensed)
	h := intercomHub(ic)
	intercomPost(h, "/api/ha/intercom", testAccountJSON, true)
	intercomPost(h, "/api/ha/intercom", `{"on": true}`, true)
	if err := clearProvisioningState(); err != nil {
		t.Fatal(err)
	}
	if s := NewIntercom(licensed).Snapshot(); s.On || s.Registrar != "" {
		t.Fatalf("after a factory reset: %+v", s)
	}
	if _, err := os.Stat(intercomEnvFile); !os.IsNotExist(err) {
		t.Fatal("the SIP password survived a factory reset")
	}
}

func TestInfoReportsIntercom(t *testing.T) {
	ic, _, _ := newTestIntercom(t, licensed)
	h := intercomHub(ic)
	req := httptest.NewRequest(http.MethodGet, "/api/ha/info", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	h.routes().ServeHTTP(rec, req)
	var info map[string]any
	json.Unmarshal(rec.Body.Bytes(), &info)
	if info["has_intercom"] != true {
		t.Fatalf("info: %s", rec.Body)
	}
}

// A ring counted while Home Assistant changes a setting stays counted: Home
// Assistant announces a ring when the count changes.
func TestARingWhileTheSettingsChangeIsCounted(t *testing.T) {
	var ringNow atomic.Bool
	var ic *Intercom
	var agent *fakeIntercomAgent
	lic := func() bool {
		// Apply asks for the license between reading the settings and
		// writing them back: the door station rings right then. Only there:
		// the watch asks too (a snapshot for a change it saw), and a ring it
		// waited for itself would never be read.
		inApply := strings.Contains(string(debug.Stack()), "(*Intercom).Apply(")
		if inApply && ringNow.CompareAndSwap(true, false) {
			agent.send("ringing", "Haustür")
			waitFor(t, "the ring to be counted", func() bool { return ic.Snapshot().Rings == 1 })
		}
		return true
	}
	ic, _, dir := newTestIntercom(t, lic)
	disp, _ := newTestDisplay(t)
	h := intercomHub(ic)
	h.disp = disp
	intercomPost(h, "/api/ha/intercom", testAccountJSON, true)
	intercomPost(h, "/api/ha/intercom", `{"on": true}`, true)
	agent = startFakeIntercomAgent(t, dir)
	go ic.Watch()
	waitFor(t, "the daemon to watch the agent", agent.watching)
	agent.send("idle", "")
	waitFor(t, "idle", func() bool { return ic.Snapshot().State == "idle" })

	ringNow.Store(true)
	if rec := intercomPost(h, "/api/ha/intercom", `{"on": true, "door_code": "999#"}`, true); rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if s := ic.Snapshot(); s.Rings != 1 || !s.DoorCodeSet {
		t.Fatalf("after the change: %+v, want the ring counted and the door code set", s)
	}
	if got := NewIntercom(licensed).Snapshot().Rings; got != 1 {
		t.Fatalf("rings kept: %d, want 1", got)
	}
}

// Between a factory reset and the reboot, a ring must not write this home's
// SIP account back: the device would come back answering its door station.
func TestAFactoryResetForgetsTheIntercomAtOnce(t *testing.T) {
	ic, u, dir := newTestIntercom(t, licensed)
	disp, displayCmds := newTestDisplay(t)
	h := intercomHub(ic)
	h.disp = disp
	intercomPost(h, "/api/ha/intercom", testAccountJSON, true)
	intercomPost(h, "/api/ha/intercom", `{"on": true}`, true)
	intercomPost(h, "/api/ha/intercom", `{"quick_dial": [{"name": "Kitchen", "number": "21"}]}`, true)
	if _, err := os.Stat(quickDialFile); err != nil {
		t.Fatal(err)
	}
	agent := startFakeIntercomAgent(t, dir)
	go ic.Watch()
	waitFor(t, "the daemon to watch the agent", agent.watching)
	agent.send("idle", "")
	waitFor(t, "idle", func() bool { return ic.Snapshot().State == "idle" })

	if err := h.factoryReset(); err != nil {
		t.Fatal(err)
	}
	u.mu.Lock()
	calls := append([]bool(nil), u.calls...)
	u.mu.Unlock()
	if len(calls) == 0 || calls[len(calls)-1] {
		t.Fatalf("unit calls %v: the reset did not stop the agent", calls)
	}
	agent.send("ringing", "Haustür")
	expectCmd(t, displayCmds, "on")
	for _, f := range []string{intercomFile, intercomEnvFile, quickDialFile} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("%s is back after a factory reset", filepath.Base(f))
		}
	}
	if s := ic.Snapshot(); s.On || s.Registrar != "" {
		t.Errorf("after a factory reset: %+v", s)
	}
}

func TestDoorCamera(t *testing.T) {
	ic, _, _ := newTestIntercom(t, licensed)
	h := intercomHub(ic)
	const path = "/api/ha/intercom"
	for _, bad := range []string{"file:///etc/hosts", "https://camera/front", "rtsp:///front", "rtsp://door/path'", "rtsp://door/\nBAD=1"} {
		body, _ := json.Marshal(map[string]string{"camera": bad})
		if rec := intercomPost(h, path, string(body), true); rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid camera %q accepted: %d", bad, rec.Code)
		}
	}
	const url = "rtsp://visitor:secret@door:8554/front"
	body := `{"camera":"` + url + `"}`
	if rec := intercomPost(h, path, body, false); rec.Code != http.StatusForbidden {
		t.Fatal("camera changed over HTTP")
	}
	rec := intercomPost(h, path, body, true)
	if rec.Code != 200 || intercomSection(t, rec)["camera_set"] != true || strings.Contains(rec.Body.String(), "secret") {
		t.Fatal("camera should be set but not disclosed")
	}
	env, err := os.ReadFile(intercomEnvFile)
	if err != nil || !strings.Contains(string(env), "DA_INTERCOM_CAMERA='"+url+"'") {
		t.Fatal("missing camera setting")
	}
	rec = intercomPost(h, path, `{"camera":""}`, true)
	if rec.Code != 200 || intercomSection(t, rec)["camera_set"] != false {
		t.Fatal("camera not removed")
	}
}

func TestDoorbellPreviewYieldsToCalls(t *testing.T) {
	ic, _, dir := newTestIntercom(t, licensed)
	h := intercomHub(ic)
	s, commands := newTestScreensaver(t)
	h.SetScreensaver(s)
	h.disp, _ = newTestDisplay(t)
	const path = "/api/ha/doorbell"
	if rec := intercomPost(h, path, "{}", false); rec.Code != http.StatusForbidden {
		t.Fatal("doorbell allowed without TLS")
	}
	ring := func() string {
		t.Helper()
		rec := intercomPost(h, path, "{}", true)
		var reply map[string]string
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &reply) != nil {
			t.Fatalf("doorbell: %s", rec.Body)
		}
		return reply["session"]
	}
	first := ring()
	expectCmd(t, commands, "start doorbell")
	second := ring()
	if first == "" || second == "" || first == second {
		t.Fatal("missing or reused session")
	}
	if err := s.stop(first); err != nil || !s.Active() {
		t.Fatal("old timer closed newer ring")
	}
	if rec := intercomPost(h, path+"?session="+second, "bad", true); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatal("expected an image")
	}
	intercomPost(h, "/api/ha/intercom", testAccountJSON, true)
	intercomPost(h, "/api/ha/intercom", `{"on":true}`, true)
	agent := startFakeIntercomAgent(t, dir)
	go ic.Watch()
	waitFor(t, "agent attached", agent.watching)
	agent.send("ringing", "Front door")
	expectCmd(t, commands, "stop")
	if ring() != "" || s.Active() {
		t.Fatal("preview over an incoming SIP call")
	}
}

func quickDialOf(t *testing.T, rec *httptest.ResponseRecorder) []any {
	t.Helper()
	l, ok := intercomSection(t, rec)["quick_dial"].([]any)
	if !ok {
		t.Fatalf("quick_dial is not a list: %s", rec.Body)
	}
	return l
}

func TestIntercomQuickDialIsKeptAndWrittenForTheDialer(t *testing.T) {
	ic, u, _ := newTestIntercom(t, licensed)
	h := intercomHub(ic)
	intercomPost(h, "/api/ha/intercom", `{"on": true}`, true)
	intercomPost(h, "/api/ha/intercom", testAccountJSON, true)
	u.mu.Lock()
	before := len(u.calls)
	u.mu.Unlock()

	rec := intercomPost(h, "/api/ha/intercom", `{"quick_dial": [{"name": "Kitchen", "number": "21"}, {"name": "  Garage ", "number": "+4930123"}]}`, true)
	if rec.Code != 200 {
		t.Fatalf("POST = %d: %s", rec.Code, rec.Body)
	}
	want := `[{"name":"Kitchen","number":"21"},{"name":"Garage","number":"+4930123"}]`
	if got, _ := json.Marshal(quickDialOf(t, rec)); string(got) != want {
		t.Fatalf("quick_dial = %s, want %s", got, want)
	}
	b, err := os.ReadFile(quickDialFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(b)) != want {
		t.Fatalf("the dialer's file holds %s, want %s", b, want)
	}
	if fi, _ := os.Stat(quickDialFile); fi.Mode().Perm() != 0o640 {
		t.Errorf("the dialer's file is %v, want 0640", fi.Mode().Perm())
	}
	if again := quickDialJSON(NewIntercom(licensed).Snapshot()); again != want {
		t.Fatalf("after a restart: %s", again)
	}
	u.mu.Lock()
	after := len(u.calls)
	u.mu.Unlock()
	if after != before {
		t.Fatalf("a quick-dial change restarted the agent: unit calls %d -> %d", before, after)
	}
}

func quickDialJSON(s intercom.State) string {
	b, _ := json.Marshal(s.QuickDial)
	return string(b)
}

func TestIntercomQuickDialIsEmptyNotMissing(t *testing.T) {
	ic, _, _ := newTestIntercom(t, licensed)
	h := intercomHub(ic)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/ha/state", nil)
	req.Header.Set("Authorization", "Bearer tok")
	h.routes().ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), `"quick_dial":[]`) {
		t.Fatalf("a fresh intercom has no empty quick_dial: %s", rec.Body)
	}
}

func TestIntercomRefusesABadQuickDial(t *testing.T) {
	ic, _, _ := newTestIntercom(t, licensed)
	h := intercomHub(ic)
	const path = "/api/ha/intercom"
	intercomPost(h, path, `{"quick_dial": [{"name": "Kitchen", "number": "21"}]}`, true)
	var twentyOne []map[string]string
	for i := 0; i < 21; i++ {
		twentyOne = append(twentyOne, map[string]string{"name": "n", "number": "1"})
	}
	many, _ := json.Marshal(map[string]any{"quick_dial": twentyOne})
	bodies := []string{
		string(many),
		`{"quick_dial": [{"name": "", "number": "1"}]}`,
		`{"quick_dial": [{"name": "   ", "number": "1"}]}`,
		`{"quick_dial": [{"name": "` + strings.Repeat("x", 41) + `", "number": "1"}]}`,
		`{"quick_dial": [{"name": "a\nb", "number": "1"}]}`,
		`{"quick_dial": [{"name": "ok", "number": "sip:1@x"}]}`,
		`{"quick_dial": [{"name": "ok", "number": "+"}]}`,
		`{"quick_dial": [{"name": "ok", "number": "1+2"}]}`,
		`{"quick_dial": [{"name": "ok", "number": ""}]}`,
		`{"quick_dial": [{"name": "ok", "number": "` + strings.Repeat("1", 33) + `"}]}`,
		`{"quick_dial": [{"name": "fine", "number": "1"}, {"name": "bad", "number": "x"}]}`,
	}
	for _, body := range bodies {
		if rec := intercomPost(h, path, body, true); rec.Code != http.StatusBadRequest {
			t.Errorf("%.80s accepted: %d", body, rec.Code)
		}
	}
	const kept = `[{"name":"Kitchen","number":"21"}]`
	if got := quickDialJSON(ic.Snapshot()); got != kept {
		t.Fatalf("the kept list changed after the refusals: %s", got)
	}
	if b, _ := os.ReadFile(quickDialFile); strings.TrimSpace(string(b)) != kept {
		t.Fatalf("the dialer's file changed after the refusals: %s", b)
	}
	// 40 characters of more than one byte each are fine: the limit counts characters.
	ok, _ := json.Marshal(map[string]any{"quick_dial": []map[string]string{{"name": strings.Repeat("ü", 40), "number": "*#1"}}})
	if rec := intercomPost(h, path, string(ok), true); rec.Code != 200 {
		t.Errorf("40 multi-byte characters refused: %d %s", rec.Code, rec.Body)
	}
}

func TestIntercomQuickDialClears(t *testing.T) {
	ic, _, _ := newTestIntercom(t, licensed)
	h := intercomHub(ic)
	const path = "/api/ha/intercom"
	intercomPost(h, path, `{"quick_dial": [{"name": "Kitchen", "number": "21"}]}`, true)
	rec := intercomPost(h, path, `{"quick_dial": []}`, true)
	if rec.Code != 200 || len(quickDialOf(t, rec)) != 0 {
		t.Fatalf("clearing: %d %s", rec.Code, rec.Body)
	}
	if b, _ := os.ReadFile(quickDialFile); strings.TrimSpace(string(b)) != "[]" {
		t.Fatalf("the dialer's file holds %q, want []", b)
	}
}

func TestIntercomQuickDialOnlyOverTLS(t *testing.T) {
	ic, _, _ := newTestIntercom(t, licensed)
	h := intercomHub(ic)
	if rec := intercomPost(h, "/api/ha/intercom", `{"quick_dial": []}`, false); rec.Code != http.StatusForbidden {
		t.Fatalf("cleartext POST = %d, want 403", rec.Code)
	}
}
