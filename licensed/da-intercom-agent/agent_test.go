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
	refuse map[string]error
}

func newFakeBaresip() *fakeBaresip {
	return &fakeBaresip{events: make(chan Event, 16), refuse: map[string]error{}}
}

func (f *fakeBaresip) Events() <-chan Event { return f.events }

func (f *fakeBaresip) Command(cmd, params string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, strings.TrimSpace(cmd+" "+params))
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
		c.SetDeadline(time.Now().Add(2 * time.Second))
		fmt.Fprintln(c, cmd)
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("%s: %v", cmd, err)
		}
		return strings.TrimSpace(line)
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
	if got := ask(c, r, "state"); got != `{"state":"idle","caller":"","number":"","ring":false,"door":false}` {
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
	if got := ask(c, r, "state"); got != `{"state":"in_call","caller":"Haustür","number":"100","ring":true,"door":true}` {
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
	if got := strings.TrimSpace(line); got != `{"state":"unregistered","caller":"","number":"","ring":false,"door":false}` {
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
