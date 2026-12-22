// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeBaresip records the commands the agent sends and lets the test play
// baresip's events.
type fakeBaresip struct {
	events chan Event
	mu     sync.Mutex
	sent   []string
	params map[string][]string // the params of each command sent, by command
	refuse map[string]error
}

func newFakeBaresip() *fakeBaresip {
	return &fakeBaresip{events: make(chan Event, 16), params: map[string][]string{}, refuse: map[string]error{}}
}

func (f *fakeBaresip) Events() <-chan Event { return f.events }

func (f *fakeBaresip) Command(cmd, params string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, strings.TrimSpace(cmd+" "+params))
	f.params[cmd] = append(f.params[cmd], params)
	return f.refuse[cmd]
}

func (f *fakeBaresip) refuseWith(cmd string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refuse[cmd] = err
}

func (f *fakeBaresip) commands() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.sent...)
}

// paramsOf are the params of every cmd sent so far.
func (f *fakeBaresip) paramsOf(cmd string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.params[cmd]...)
}

func startAgent(t *testing.T, cfg Config) (*Agent, *fakeBaresip) {
	t.Helper()
	b := newFakeBaresip()
	if cfg.RetryEvery == 0 {
		cfg.RetryEvery = time.Hour
	}
	if cfg.RegInterval == 0 {
		cfg.RegInterval = 600
	}
	a := NewAgent(cfg, b)
	done := make(chan struct{})
	go func() { a.Run(); close(done) }()
	t.Cleanup(func() { a.Stop(); <-done })
	return a, b
}

func waitStatus(t *testing.T, a *Agent, want Status) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if a.Status() == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("status %+v, want %+v", a.Status(), want)
}

// doorStation is the door station's number in these tests: ring is a call
// from it, call one from anyone else.
const doorStation = "100"

func ring(b *fakeBaresip, name string) {
	b.events <- Event{Class: "call", Type: "CALL_INCOMING", ID: "c1", PeerURI: "sip:100@fritz.box", PeerName: name}
}

func call(b *fakeBaresip, name string) {
	b.events <- Event{Class: "call", Type: "CALL_INCOMING", ID: "c1", PeerURI: "sip:21@fritz.box;user=phone", PeerName: name}
}

// rang is the status of a ring from the door station, talking the status of
// that call once answered.
func rang(caller string) Status {
	return Status{State: stateRinging, Caller: caller, Number: doorStation, Ring: true}
}

func talking(caller string) Status {
	return Status{State: stateInCall, Caller: caller, Number: doorStation, Ring: true}
}

func TestAgentAsksForRegistrationAtStart(t *testing.T) {
	a, b := startAgent(t, Config{RegInterval: 600})
	waitStatus(t, a, Status{State: stateUnregistered})
	deadline := time.Now().Add(2 * time.Second)
	for len(b.commands()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := b.commands(); len(got) == 0 || got[0] != "uareg 600 0" {
		t.Fatalf("commands %q, want a registration first", got)
	}
}

func TestAgentFollowsRegistration(t *testing.T) {
	a, b := startAgent(t, Config{})
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	waitStatus(t, a, Status{State: stateIdle})
	b.events <- Event{Class: "register", Type: "REGISTER_FAIL", Param: "401 Unauthorized"}
	waitStatus(t, a, Status{State: stateUnregistered})
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	waitStatus(t, a, Status{State: stateIdle})
	b.events <- Event{Class: "register", Type: "UNREGISTERING"}
	waitStatus(t, a, Status{State: stateUnregistered})
}

func TestAgentRetriesRegistrationWhileUnregistered(t *testing.T) {
	a, b := startAgent(t, Config{RetryEvery: 20 * time.Millisecond})
	waitStatus(t, a, Status{State: stateUnregistered})
	time.Sleep(100 * time.Millisecond)
	if n := strings.Count(strings.Join(b.commands(), "\n"), "uareg"); n < 3 {
		t.Fatalf("%d registrations while unregistered, want retries", n)
	}
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	waitStatus(t, a, Status{State: stateIdle})
	n := len(b.commands())
	time.Sleep(100 * time.Millisecond)
	if len(b.commands()) != n {
		t.Fatalf("still retrying once registered: %q", b.commands()[n:])
	}
}

func TestAgentRingAnswerDoorHangup(t *testing.T) {
	a, b := startAgent(t, Config{DoorCode: "1234#", DoorStation: doorStation})
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	waitStatus(t, a, Status{State: stateIdle})

	if err := a.Answer(); err == nil {
		t.Fatal("answered with nothing ringing")
	}
	ring(b, "Haustür")
	waitStatus(t, a, rang("Haustür"))
	if err := a.Door(); err == nil {
		t.Fatal("opened the door before the call was answered")
	}
	if err := a.Answer(); err != nil {
		t.Fatal(err)
	}
	b.events <- Event{Class: "call", Type: "CALL_ESTABLISHED", ID: "c1", PeerName: "Haustür"}
	waitStatus(t, a, talking("Haustür"))
	if err := a.Door(); err != nil {
		t.Fatal(err)
	}
	if err := a.Hangup(); err != nil {
		t.Fatal(err)
	}
	b.events <- Event{Class: "call", Type: "CALL_CLOSED", ID: "c1"}
	waitStatus(t, a, Status{State: stateIdle})

	want := []string{"uareg 600 0", "accept", "sndcode 1234#", "hangup"}
	if got := b.commands(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("commands %q, want %q", got, want)
	}
}

func TestAgentHangsUpWhileRinging(t *testing.T) {
	a, b := startAgent(t, Config{DoorStation: doorStation})
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	ring(b, "")
	// No display name: the caller is its number.
	waitStatus(t, a, rang(doorStation))
	if err := a.Hangup(); err != nil {
		t.Fatal(err)
	}
	if err := a.Hangup(); err != nil {
		t.Fatal(err) // twice is fine: the call may not have closed yet
	}
	b.events <- Event{Class: "call", Type: "CALL_CLOSED", ID: "c1"}
	waitStatus(t, a, Status{State: stateIdle})
	if err := a.Hangup(); err == nil {
		t.Fatal("hung up with no call")
	}
}

func TestAgentDoorNeedsACode(t *testing.T) {
	a, b := startAgent(t, Config{DoorStation: doorStation})
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	ring(b, "Haustür")
	b.events <- Event{Class: "call", Type: "CALL_ESTABLISHED", ID: "c1"}
	waitStatus(t, a, talking("Haustür"))
	if err := a.Door(); err == nil || !strings.Contains(err.Error(), "door code") {
		t.Fatalf("door without a code: %v", err)
	}
	for _, c := range b.commands() {
		if strings.HasPrefix(c, "sndcode") {
			t.Fatalf("sent %q", c)
		}
	}
}

func TestAgentReportsBaresipRefusal(t *testing.T) {
	a, b := startAgent(t, Config{DoorStation: doorStation})
	b.refuseWith("accept", errors.New("no incoming call"))
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	ring(b, "Haustür")
	waitStatus(t, a, rang("Haustür"))
	if err := a.Answer(); err == nil || !strings.Contains(err.Error(), "no incoming call") {
		t.Fatalf("answer: %v", err)
	}
}

// A call closed while unregistered, e.g. the registration expired during the
// call, goes back to unregistered, not idle.
func TestAgentCallClosedWhileUnregistered(t *testing.T) {
	a, b := startAgent(t, Config{DoorStation: doorStation})
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	ring(b, "Haustür")
	waitStatus(t, a, rang("Haustür"))
	b.events <- Event{Class: "register", Type: "REGISTER_FAIL"}
	b.events <- Event{Class: "call", Type: "CALL_CLOSED", ID: "c1"}
	waitStatus(t, a, Status{State: stateUnregistered})
}

// Events of other calls (another one rang while one is under way and was
// turned away) do not change the call shown.
func TestAgentIgnoresOtherCalls(t *testing.T) {
	a, b := startAgent(t, Config{DoorStation: doorStation})
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	ring(b, "Haustür")
	b.events <- Event{Class: "call", Type: "CALL_ESTABLISHED", ID: "c1"}
	waitStatus(t, a, talking("Haustür"))
	b.events <- Event{Class: "call", Type: "CALL_INCOMING", ID: "c2", PeerName: "Garage"}
	b.events <- Event{Class: "call", Type: "CALL_CLOSED", ID: "c2"}
	time.Sleep(50 * time.Millisecond)
	waitStatus(t, a, talking("Haustür"))
}

func TestAgentEndsWhenBaresipGoes(t *testing.T) {
	b := newFakeBaresip()
	a := NewAgent(Config{RetryEvery: time.Hour, RegInterval: 600}, b)
	done := make(chan error, 1)
	go func() { done <- a.Run() }()
	close(b.events)
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Run returned no error when baresip went")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run kept going without baresip")
	}
	if a.Status().State != stateError {
		t.Fatalf("status %+v", a.Status())
	}
}

func TestControlProtocol(t *testing.T) {
	a, b := startAgent(t, Config{DoorCode: "9", DoorStation: doorStation})
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	waitStatus(t, a, Status{State: stateIdle})

	dial := func() (net.Conn, *bufio.Reader) {
		c, s := net.Pipe()
		go a.ServeControl(s)
		t.Cleanup(func() { c.Close() })
		return c, bufio.NewReader(c)
	}
	ask := func(c net.Conn, r *bufio.Reader, cmd string) string {
		t.Helper()
		return askControl(t, c, r, cmd)
	}
	readStatus := func(r *bufio.Reader) Status {
		t.Helper()
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		var s Status
		if err := json.Unmarshal([]byte(line), &s); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		return s
	}

	c, r := dial()
	// door: whether the door can be opened from this call, so the ring
	// overlay only offers it when it can: never without a call.
	if got := ask(c, r, "state"); got != `{"state":"idle","caller":"","number":"","ring":false,"outgoing":false,"door":false}` {
		t.Fatalf("state: %s", got)
	}
	if got := ask(c, r, "answer"); !strings.HasPrefix(got, "error ") {
		t.Fatalf("answer while idle: %s", got)
	}
	if got := ask(c, r, "nonsense"); !strings.HasPrefix(got, "error ") {
		t.Fatalf("nonsense: %s", got)
	}

	w, wr := dial()
	w.SetDeadline(time.Now().Add(2 * time.Second))
	fmt.Fprintln(w, "watch")
	if s := readStatus(wr); s != (Status{State: stateIdle}) {
		t.Fatalf("watch first %+v", s)
	}
	ring(b, "Haustür")
	if s := readStatus(wr); s != rang("Haustür") {
		t.Fatalf("watch ring %+v", s)
	}
	if got := ask(c, r, "answer"); got != "ok" {
		t.Fatalf("answer: %s", got)
	}
	b.events <- Event{Class: "call", Type: "CALL_ESTABLISHED", ID: "c1"}
	if s := readStatus(wr); s != talking("Haustür") {
		t.Fatalf("watch call %+v", s)
	}
	if got := ask(c, r, "state"); got != `{"state":"in_call","caller":"Haustür","number":"100","ring":true,"outgoing":false,"door":true}` {
		t.Fatalf("state in a ring's call: %s", got)
	}
	if got := ask(c, r, "door"); got != "ok" {
		t.Fatalf("door: %s", got)
	}
	if got := ask(c, r, "hangup"); got != "ok" {
		t.Fatalf("hangup: %s", got)
	}
}

func TestStateSaysWhenThereIsNoDoorCode(t *testing.T) {
	a, _ := startAgent(t, Config{})
	c, s := net.Pipe()
	go a.ServeControl(s)
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	fmt.Fprintln(c, "state")
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(line); got != `{"state":"unregistered","caller":"","number":"","ring":false,"outgoing":false,"door":false}` {
		t.Fatalf("state: %s", got)
	}
}

// A call nobody hangs up ends by itself: the microphone is open while it
// lasts, and the ring overlay goes after the same time.
func TestAgentEndsACallThatGoesOnTooLong(t *testing.T) {
	a, b := startAgent(t, Config{MaxCall: 50 * time.Millisecond, DoorStation: doorStation})
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	ring(b, "Haustür")
	waitStatus(t, a, rang("Haustür"))
	b.events <- Event{Class: "call", Type: "CALL_ESTABLISHED", ID: "c1"}
	waitStatus(t, a, talking("Haustür"))
	deadline := time.Now().Add(2 * time.Second)
	for !slices.Contains(b.commands(), "hangup") && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !slices.Contains(b.commands(), "hangup") {
		t.Fatalf("commands %q: the call was never ended", b.commands())
	}

	// The limit is the call's: one that ended in time is left alone, and the
	// next one gets the whole time again.
	b.events <- Event{Class: "call", Type: "CALL_CLOSED", ID: "c1"}
	waitStatus(t, a, Status{State: stateIdle})
	b.events <- Event{Class: "call", Type: "CALL_INCOMING", ID: "c2", PeerURI: "sip:100@fritz.box", PeerName: "Haustür"}
	b.events <- Event{Class: "call", Type: "CALL_ESTABLISHED", ID: "c2"}
	waitStatus(t, a, talking("Haustür"))
	b.events <- Event{Class: "call", Type: "CALL_CLOSED", ID: "c2"}
	waitStatus(t, a, Status{State: stateIdle})
	n := len(b.commands())
	time.Sleep(150 * time.Millisecond)
	if got := b.commands()[n:]; len(got) != 0 {
		t.Fatalf("commands after a call that ended in time: %q", got)
	}
}

// The default limit is the ring overlay's (licensed/da-intercom-overlay, STUCK).
func TestAgentHasACallLimitByDefault(t *testing.T) {
	if a := NewAgent(Config{}, newFakeBaresip()); a.cfg.MaxCall != 15*time.Minute {
		t.Fatalf("call limit %v, want 15m", a.cfg.MaxCall)
	}
}

// A call from anyone but the door station is a call, not a ring: it is
// answered and hung up the same, but the door code never goes to it.
func TestAgentCallFromAnyoneElseNeverOpensTheDoor(t *testing.T) {
	a, b := startAgent(t, Config{DoorCode: "1234#", DoorStation: doorStation})
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	call(b, "Handy")
	waitStatus(t, a, Status{State: stateRinging, Caller: "Handy", Number: "21"})
	if err := a.Answer(); err != nil {
		t.Fatal(err)
	}
	b.events <- Event{Class: "call", Type: "CALL_ESTABLISHED", ID: "c1"}
	waitStatus(t, a, Status{State: stateInCall, Caller: "Handy", Number: "21"})
	if err := a.Door(); err == nil || !strings.Contains(err.Error(), "not from the door station") {
		t.Fatalf("door in a call from someone else: %v", err)
	}
	if err := a.Hangup(); err != nil {
		t.Fatal(err)
	}
	for _, c := range b.commands() {
		if strings.HasPrefix(c, "sndcode") {
			t.Fatalf("sent the door code to someone else: %q", c)
		}
	}
}

// Without a door station set, nobody's call is a ring, and the door code goes
// nowhere: the door station cannot be told from anyone else.
func TestAgentWithoutADoorStationHasNoRings(t *testing.T) {
	a, b := startAgent(t, Config{DoorCode: "1234#"})
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	ring(b, "Haustür")
	waitStatus(t, a, Status{State: stateRinging, Caller: "Haustür", Number: doorStation})
	b.events <- Event{Class: "call", Type: "CALL_ESTABLISHED", ID: "c1"}
	waitStatus(t, a, Status{State: stateInCall, Caller: "Haustür", Number: doorStation})
	if err := a.Door(); err == nil {
		t.Fatal("opened the door without a door station set")
	}
}

// The number is the user part of the caller's SIP address, however the
// registrar writes it.
func TestCallerNumber(t *testing.T) {
	for uri, want := range map[string]string{
		"sip:100@fritz.box":                      "100",
		"sips:100@fritz.box":                     "100",
		"<sip:**620@192.168.178.1:5060>":         "**620",
		"sip:21@fritz.box;user=phone":            "21",
		"sip:door@192.168.178.219;transport=udp": "door",
		"tel:+4930123456":                        "+4930123456",
		"sip:fritz.box":                          "",
		"":                                       "",
	} {
		if got := callerNumber(uri); got != want {
			t.Errorf("callerNumber(%q) = %q, want %q", uri, got, want)
		}
	}
}

// dialled is the status of an outgoing call to number that the far end has
// not answered yet.
func dialled(number string) Status {
	return Status{State: stateCalling, Caller: number, Number: number, Outgoing: true}
}

func outgoing(b *fakeBaresip, id, uri string) {
	b.events <- Event{Class: "call", Type: "CALL_OUTGOING", ID: id, PeerURI: uri}
}

func TestAgentDialPlacesACall(t *testing.T) {
	a, b := startAgent(t, Config{})
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	waitStatus(t, a, Status{State: stateIdle})
	if err := a.Dial("600"); err != nil {
		t.Fatal(err)
	}
	if got := b.paramsOf("dial"); !slices.Equal(got, []string{"600"}) {
		t.Fatalf("dial params %q, want 600", got)
	}
	outgoing(b, "o1", "sip:600@fritz.box")
	waitStatus(t, a, dialled("600"))
	b.events <- Event{Class: "call", Type: "CALL_ESTABLISHED", ID: "o1"}
	waitStatus(t, a, Status{State: stateInCall, Caller: "600", Number: "600", Outgoing: true})
	b.events <- Event{Class: "call", Type: "CALL_CLOSED", ID: "o1"}
	waitStatus(t, a, Status{State: stateIdle})
}

func TestAgentDialRefusals(t *testing.T) {
	a, b := startAgent(t, Config{DoorStation: doorStation})
	if err := a.Dial("600"); !errors.Is(err, errNotRegistered) {
		t.Fatalf("dial unregistered: %v", err)
	}
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	waitStatus(t, a, Status{State: stateIdle})
	for _, n := range []string{"", "6 0", "1+2", "sip:600@x", "600;x", strings.Repeat("1", 33)} {
		if err := a.Dial(n); !errors.Is(err, errBadNumber) {
			t.Errorf("dial %q: %v, want errBadNumber", n, err)
		}
	}
	ring(b, "Haustür")
	waitStatus(t, a, rang("Haustür"))
	if err := a.Dial("600"); !errors.Is(err, errBusy) {
		t.Fatalf("dial during a ring: %v", err)
	}
	b.events <- Event{Class: "call", Type: "CALL_CLOSED", ID: "c1"}
	waitStatus(t, a, Status{State: stateIdle})
	outgoing(b, "o1", "sip:600@fritz.box")
	waitStatus(t, a, dialled("600"))
	if err := a.Dial("601"); !errors.Is(err, errBusy) {
		t.Fatalf("dial during an outgoing call: %v", err)
	}
	if got := b.paramsOf("dial"); len(got) != 0 {
		t.Fatalf("refused dials reached baresip: %q", got)
	}
}

func TestValidNumber(t *testing.T) {
	for n, want := range map[string]bool{
		"600": true, "+4930123": true, "*21#": true, strings.Repeat("1", 32): true,
		"": false, "+": false, "6 0": false, "1+2": false, "++1": false, "sip:600@x": false,
		"600;x": false, strings.Repeat("1", 33): false,
	} {
		if validNumber(n) != want {
			t.Errorf("validNumber(%q) = %v, want %v", n, !want, want)
		}
	}
}

// A quick-dial entry may be the door station's number: it is still a call
// the device placed, with no door code and no ring.
func TestAgentOutgoingCallToTheDoorStationIsNoRing(t *testing.T) {
	a, b := startAgent(t, Config{DoorStation: doorStation, DoorCode: "1234"})
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	waitStatus(t, a, Status{State: stateIdle})
	if err := a.Dial(doorStation); err != nil {
		t.Fatal(err)
	}
	outgoing(b, "o1", "sip:100@fritz.box")
	b.events <- Event{Class: "call", Type: "CALL_ESTABLISHED", ID: "o1"}
	waitStatus(t, a, Status{State: stateInCall, Caller: "100", Number: "100", Outgoing: true})
	if a.Status().Ring {
		t.Fatal("an outgoing call to the door station is a ring")
	}
	if err := a.Door(); !errors.Is(err, errNotARing) {
		t.Fatalf("door: %v, want errNotARing", err)
	}
	c, s := net.Pipe()
	go a.ServeControl(s)
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	fmt.Fprintln(c, "state")
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(line, `"door":false`) || !strings.Contains(line, `"outgoing":true`) {
		t.Fatalf("state: %s", line)
	}
}

func TestAgentTurnsAwayARingWhileCalling(t *testing.T) {
	a, b := startAgent(t, Config{DoorStation: doorStation})
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	waitStatus(t, a, Status{State: stateIdle})
	outgoing(b, "o1", "sip:600@fritz.box")
	waitStatus(t, a, dialled("600"))
	b.events <- Event{Class: "call", Type: "CALL_INCOMING", ID: "c2", PeerURI: "sip:100@fritz.box"}
	time.Sleep(50 * time.Millisecond)
	waitStatus(t, a, dialled("600"))
}

// call_max_calls turns away only incoming calls: baresip places a dial while a
// ring it has not yet reported is on, and its CALL_OUTGOING then comes while
// the agent holds the ring. The agent ends that outgoing call by its id, so
// no call goes on that the screen does not show, and leaves the ring alone.
func TestAgentEndsAnOutgoingCallPlacedDuringARing(t *testing.T) {
	a, b := startAgent(t, Config{DoorStation: doorStation})
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	waitStatus(t, a, Status{State: stateIdle})
	ring(b, "Haustür")
	outgoing(b, "o1", "sip:600@fritz.box")
	waitCommand(t, b, "hangup o1")
	waitStatus(t, a, rang("Haustür"))
	if got := b.commands(); slices.Contains(got, "hangupall") || slices.Contains(got, "hangup") {
		t.Fatalf("commands %q: ended more than the outgoing call", got)
	}
}

// Two dials racing each other: the second outgoing call is ended, the one the
// agent follows goes on.
func TestAgentEndsASecondOutgoingCall(t *testing.T) {
	a, b := startAgent(t, Config{})
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	outgoing(b, "o1", "sip:600@fritz.box")
	waitStatus(t, a, dialled("600"))
	outgoing(b, "o2", "sip:601@fritz.box")
	waitCommand(t, b, "hangup o2")
	waitStatus(t, a, dialled("600"))
	if got := b.commands(); slices.Contains(got, "hangupall") {
		t.Fatalf("commands %q: ended the call the agent follows", got)
	}
}

func waitCommand(t *testing.T, b *fakeBaresip, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !slices.Contains(b.commands(), want) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !slices.Contains(b.commands(), want) {
		t.Fatalf("commands %q, want %q", b.commands(), want)
	}
}

// baresip's "hangup" ends the call its menu selected, and an outgoing call is
// never selected: it answers "no active call" (seen against Asterisk). The
// agent ends its own calls with "hangupall".
func TestAgentHangsUpAnOutgoingCallWithHangupall(t *testing.T) {
	a, b := startAgent(t, Config{})
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	outgoing(b, "o1", "sip:600@fritz.box")
	waitStatus(t, a, dialled("600"))
	if err := a.Hangup(); err != nil {
		t.Fatal(err)
	}
	if got := b.commands(); !slices.Contains(got, "hangupall") || slices.Contains(got, "hangup") {
		t.Fatalf("commands %q: want hangupall for an outgoing call", got)
	}
}

func TestAgentOutgoingCallRejected(t *testing.T) {
	a, b := startAgent(t, Config{})
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	outgoing(b, "o1", "sip:600@fritz.box")
	waitStatus(t, a, dialled("600"))
	b.events <- Event{Class: "call", Type: "CALL_CLOSED", ID: "o1"}
	waitStatus(t, a, Status{State: stateIdle})
}

func TestAgentEndsAnOutgoingCallAfterItsOwnLimit(t *testing.T) {
	a, b := startAgent(t, Config{MaxCall: 50 * time.Millisecond, MaxOutgoingCall: 300 * time.Millisecond})
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	outgoing(b, "o1", "sip:600@fritz.box")
	b.events <- Event{Class: "call", Type: "CALL_ESTABLISHED", ID: "o1"}
	waitStatus(t, a, Status{State: stateInCall, Caller: "600", Number: "600", Outgoing: true})
	time.Sleep(150 * time.Millisecond)
	if slices.Contains(b.commands(), "hangupall") {
		t.Fatalf("commands %q: hung up at the incoming limit", b.commands())
	}
	deadline := time.Now().Add(time.Second)
	for !slices.Contains(b.commands(), "hangupall") && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !slices.Contains(b.commands(), "hangupall") {
		t.Fatalf("commands %q: the outgoing call was never ended", b.commands())
	}
}

func TestAgentHasAnOutgoingCallLimitByDefault(t *testing.T) {
	if a := NewAgent(Config{}, newFakeBaresip()); a.cfg.MaxOutgoingCall != 60*time.Minute {
		t.Fatalf("outgoing call limit %v, want 60m", a.cfg.MaxOutgoingCall)
	}
}

func TestControlDialRefusesWhatIsNotANumber(t *testing.T) {
	a, b := startAgent(t, Config{})
	b.events <- Event{Class: "register", Type: "REGISTER_OK"}
	waitStatus(t, a, Status{State: stateIdle})
	c, s := net.Pipe()
	go a.ServeControl(s)
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	r := bufio.NewReader(c)
	if got := askControl(t, c, r, "dial 600"); got != "ok" {
		t.Fatalf("dial 600: %s", got)
	}
	for _, cmd := range []string{"dial  600", "dial sip:600@x", "dial", "dial 600;x"} {
		if got := askControl(t, c, r, cmd); !strings.HasPrefix(got, "error ") {
			t.Errorf("%q: %s, want an error", cmd, got)
		}
	}
	if got := b.paramsOf("dial"); !slices.Equal(got, []string{"600"}) {
		t.Fatalf("dial reached baresip with %q, want only 600", got)
	}
}

// askControl sends one control command and returns the reply line.
func askControl(t *testing.T, c net.Conn, r *bufio.Reader, cmd string) string {
	t.Helper()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	fmt.Fprintln(c, cmd)
	line, err := r.ReadString('\n')
	if err != nil {
		t.Fatalf("%s: %v", cmd, err)
	}
	return strings.TrimSpace(line)
}
