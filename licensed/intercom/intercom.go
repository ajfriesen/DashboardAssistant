// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

// Package intercom is the intercom app (licensed/intercom.nix, docs/adr/0023)
// as the daemon serves it to Home Assistant: a switch, the SIP account, the
// door code and the door station, the agent's live state, counts of rings and
// other calls, and the call actions.
package intercom

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

// Unit is the agent's systemd unit; it must match licensed/intercom.nix and
// its polkit rule.
const Unit = "da-intercom.service"

var (
	ErrUnavailable = errors.New("the intercom is not part of this build")
	ErrBadRequest  = errors.New("bad request")
	ErrNotLicensed = errors.New("the intercom needs a license for this device")
	// ErrNotNow is a call action the intercom cannot take in its state: off,
	// nothing ringing, the call not answered.
	ErrNotNow = errors.New("not now")
	// ErrAgentDown is an agent that should be running and does not answer.
	ErrAgentDown = errors.New("the intercom agent is not reachable")
)

// QuickDialEntry is one line of the quick-dial list: a name to show and the
// number to dial (ADR 0026).
type QuickDialEntry struct {
	Name   string `json:"name"`
	Number string `json:"number"`
}

// State is the snapshot's intercom section. The password and the door code
// never leave the device: only whether a door code is set.
//
// A call from the door station is a ring (Ring), and the only kind the door
// is opened to; a call from anyone else is just a call. Rings and Calls count
// each kind since the device was set up, so Home Assistant announces each.
//
// An outgoing call the device placed (ADR 0026) is reported as in_call from
// the first ring at the far end, with no Caller or Number, and is counted
// in neither Rings nor Calls.
type State struct {
	On          bool   `json:"on"`
	State       string `json:"state"`
	Registrar   string `json:"registrar"`
	Username    string `json:"username"`
	DoorStation string `json:"door_station"`
	Caller      string `json:"caller"`
	Number      string `json:"number"`
	Ring        bool   `json:"ring"`
	Rings       int    `json:"rings"`
	Calls       int    `json:"calls"`
	CameraSet   bool   `json:"camera_set"`
	DoorCodeSet bool   `json:"door_code_set"`
	Licensed    bool   `json:"licensed"`
	// QuickDial is never nil, so that Home Assistant can tell an intercom
	// that has it from one that has not.
	QuickDial []QuickDialEntry `json:"quick_dial"`
}

// Config is what the daemon hands over: whether the build ships the intercom,
// where things are kept, and how to reach systemd.
type Config struct {
	Available    bool
	Control      string // the agent's control socket
	SettingsFile string // the daemon's copy of the settings, 0600
	EnvFile      string // the agent's EnvironmentFile, 0600

	SetUnit   func(on bool) error
	UnitState func() (string, error)
	WriteFile func(path string, data []byte, mode os.FileMode) error

	// QuickDialFile is where the quick-dial list is written for the dialer,
	// through WriteQuickDial, which sets who may read it.
	QuickDialFile  string
	WriteQuickDial func(path string, data []byte) error

	// Licensed reports whether the device is licensed (licensed/license).
	// nil is never licensed.
	Licensed func() bool
}

// settings is what is kept, in SettingsFile.
type settings struct {
	On        bool   `json:"on"`
	Registrar string `json:"registrar"`
	Username  string `json:"username"`
	Password  string `json:"password"`
	Camera    string `json:"camera"`
	DoorCode  string `json:"door_code"`
	// The door station's number, as the registrar presents it.
	DoorStation string           `json:"door_station"`
	Rings       int              `json:"rings"`
	Calls       int              `json:"calls"`
	QuickDial   []QuickDialEntry `json:"quick_dial"`
}

func (s settings) configured() bool { return s.Registrar != "" && s.Username != "" }

// Change is a request to change the settings; nil fields stay as they are.
type Change struct {
	On        *bool   `json:"on"`
	Registrar *string `json:"registrar"`
	Username  *string `json:"username"`
	Password  *string `json:"password"`
	Camera    *string `json:"camera"`
	DoorCode  *string `json:"door_code"`
	// DoorStation is the door station's number.
	DoorStation *string `json:"door_station"`
	// QuickDial replaces the whole list; empty clears it.
	QuickDial *[]QuickDialEntry `json:"quick_dial"`
}

func (c Change) empty() bool {
	return c.On == nil && c.Registrar == nil && c.Username == nil && c.Password == nil && c.DoorCode == nil &&
		c.DoorStation == nil && c.Camera == nil && c.QuickDial == nil
}

// agentStatus is one line of the agent's watch.
type agentStatus struct {
	State  string `json:"state"`
	Caller string `json:"caller"`
	Number string `json:"number"`
	Ring   bool   `json:"ring"`
	// Outgoing is a call the device placed (ADR 0026).
	Outgoing bool `json:"outgoing"`
}

// Intercom holds the settings and follows the agent.
//
// Like voice, on/off is StartUnit/StopUnit of a unit no target wants, and the
// choice is kept here and applied by Reconcile at daemon start. The agent runs
// while the switch is on, the device is licensed and an account is set. It
// reads the account from EnvFile when it starts, so a new account restarts it.
type Intercom struct {
	cfg Config

	// applyMu makes changes to the settings one at a time: Apply and Forget.
	// The agent's watch only counts rings, under mu.
	applyMu sync.Mutex

	mu         sync.Mutex
	s          settings
	agent      agentStatus // from the agent's watch; State "" while not connected
	stopFailed bool        // systemd refused the last stop, so the agent may still be running
	forgotten  bool        // a factory reset is under way: nothing is kept any more
	observer   func()
	onIncoming func()
}

// New reads the settings kept from before. Everything is off on a fresh
// device.
func New(cfg Config) *Intercom {
	ic := &Intercom{cfg: cfg}
	if !cfg.Available {
		return ic
	}
	if b, err := os.ReadFile(cfg.SettingsFile); err == nil {
		if err := json.Unmarshal(b, &ic.s); err != nil {
			log.Printf("intercom: %s: %v", cfg.SettingsFile, err)
		}
	}
	return ic
}

// SetObserver registers a callback fired (outside the lock) after any change.
func (ic *Intercom) SetObserver(f func()) {
	ic.mu.Lock()
	ic.observer = f
	ic.mu.Unlock()
}

// SetOnIncoming registers a callback fired when a call comes in, a ring or
// anyone else's.
func (ic *Intercom) SetOnIncoming(f func()) {
	ic.mu.Lock()
	ic.onIncoming = f
	ic.mu.Unlock()
}

func (ic *Intercom) notify() {
	ic.mu.Lock()
	obs := ic.observer
	ic.mu.Unlock()
	if obs != nil {
		obs()
	}
}

// Available reports whether this build ships the intercom.
func (ic *Intercom) Available() bool { return ic.cfg.Available }

// On reports the switch.
func (ic *Intercom) On() bool {
	ic.mu.Lock()
	defer ic.mu.Unlock()
	return ic.s.On
}

// Busy reports a ring, a call or an outgoing call under way: the screen saver
// stays away.
func (ic *Intercom) Busy() bool {
	ic.mu.Lock()
	defer ic.mu.Unlock()
	return ic.agent.State == "ringing" || ic.agent.State == "calling" || ic.agent.State == "in_call"
}

func (ic *Intercom) licensed() bool {
	return ic.cfg.Licensed != nil && ic.cfg.Licensed()
}

// shouldRun is whether the agent should be running.
func (ic *Intercom) shouldRun() bool {
	ic.mu.Lock()
	s := ic.s
	ic.mu.Unlock()
	return s.On && s.configured() && ic.licensed()
}

// Snapshot is the snapshot's intercom section.
func (ic *Intercom) Snapshot() State {
	ic.mu.Lock()
	s := ic.s
	agent := ic.agent
	stopFailed := ic.stopFailed
	ic.mu.Unlock()
	st := State{
		On:          s.On,
		Registrar:   s.Registrar,
		Username:    s.Username,
		DoorStation: s.DoorStation,
		Rings:       s.Rings,
		Calls:       s.Calls,
		CameraSet:   s.Camera != "",
		DoorCodeSet: s.DoorCode != "",
		Licensed:    ic.licensed(),
		QuickDial:   append([]QuickDialEntry{}, s.QuickDial...),
		State:       agent.State,
		Caller:      agent.Caller,
		Number:      agent.Number,
		Ring:        agent.Ring,
	}
	switch {
	case !s.On && stopFailed:
		// Switched off, but systemd refused to stop the agent: not "off" while
		// it may still answer calls.
		st.State = "error"
	case !s.On:
		st.State = "off"
	case !st.Licensed:
		st.State = "unlicensed"
	case !s.configured():
		st.State = "unconfigured"
	case st.State == "":
		// Starting, or not running: the agent has not said yet.
		st.State = "unregistered"
		if unit, err := ic.cfg.UnitState(); err == nil && unit == "failed" {
			st.State = "error"
		}
	}
	if st.State == "calling" {
		// Home Assistant never sees "calling" (ADR 0026): an outgoing call is
		// a call in progress.
		st.State = "in_call"
	}
	if st.State != "ringing" && st.State != "in_call" || agent.Outgoing {
		// Nor the number the device dialed.
		st.Caller, st.Number, st.Ring = "", "", false
	}
	return st
}

// Apply changes the settings: all of them are checked before any changes. A
// new account restarts a running agent; switching on needs a license.
func (ic *Intercom) Apply(c Change) error {
	if !ic.cfg.Available {
		return ErrUnavailable
	}
	if c.empty() {
		return fmt.Errorf("%w: nothing to set: send on, registrar, username, password, door_code, camera, door_station or quick_dial", ErrBadRequest)
	}
	ic.applyMu.Lock()
	defer ic.applyMu.Unlock()
	ic.mu.Lock()
	next := ic.s
	ic.mu.Unlock()
	if c.Registrar != nil {
		next.Registrar = strings.TrimSpace(*c.Registrar)
	}
	if c.Username != nil {
		next.Username = strings.TrimSpace(*c.Username)
	}
	if c.Password != nil {
		next.Password = *c.Password
	}
	if c.Camera != nil {
		next.Camera = strings.TrimSpace(*c.Camera)
	}
	if c.DoorCode != nil {
		next.DoorCode = strings.TrimSpace(*c.DoorCode)
	}
	if c.DoorStation != nil {
		next.DoorStation = strings.TrimSpace(*c.DoorStation)
	}
	if c.QuickDial != nil {
		next.QuickDial = make([]QuickDialEntry, 0, len(*c.QuickDial))
		for _, e := range *c.QuickDial {
			next.QuickDial = append(next.QuickDial, QuickDialEntry{Name: strings.TrimSpace(e.Name), Number: e.Number})
		}
	}
	if err := validate(next); err != nil {
		return fmt.Errorf("%w: %v", ErrBadRequest, err)
	}
	if c.On != nil {
		if *c.On && !ic.licensed() {
			return ErrNotLicensed
		}
		next.On = *c.On
	}

	ic.mu.Lock()
	prev := ic.s
	// A ring or call counted while this was checked stays counted: Home
	// Assistant announces each when its count changes.
	next.Rings, next.Calls = prev.Rings, prev.Calls
	accountChanged := next.Registrar != prev.Registrar || next.Username != prev.Username ||
		next.Camera != prev.Camera || next.Password != prev.Password || next.DoorCode != prev.DoorCode || next.DoorStation != prev.DoorStation
	ic.s = next
	ic.mu.Unlock()
	ic.save()

	run := ic.shouldRun()
	wasRunning := prev.On && prev.configured() && ic.licensed()
	var err error
	switch {
	case run && wasRunning && accountChanged:
		// The agent reads the account when it starts.
		if err = ic.cfg.SetUnit(false); err == nil {
			err = ic.cfg.SetUnit(true)
		}
	case run != wasRunning || c.On != nil:
		err = ic.cfg.SetUnit(run)
	}
	ic.mu.Lock()
	ic.stopFailed = !run && err != nil
	if !run {
		ic.agent = agentStatus{}
	}
	ic.mu.Unlock()
	ic.notify()
	return err
}

// Reconcile applies the kept settings at daemon start; nothing else starts the
// agent.
func (ic *Intercom) Reconcile() {
	if !ic.cfg.Available {
		return
	}
	if err := ic.cfg.SetUnit(ic.shouldRun()); err != nil {
		log.Printf("intercom: reconcile: %v", err)
	}
}

// LicenseChanged is called when the license changes: the agent runs while the
// switch is on, an account is set and the device is licensed. The switch stays
// as it is, so the agent comes back with the license.
func (ic *Intercom) LicenseChanged() {
	if !ic.cfg.Available || !ic.On() {
		ic.notify()
		return
	}
	run := ic.shouldRun()
	if err := ic.cfg.SetUnit(run); err != nil {
		log.Printf("intercom: license changed: %v", err)
	}
	if !run {
		ic.mu.Lock()
		ic.agent = agentStatus{}
		ic.mu.Unlock()
	}
	ic.notify()
}

// Forget is a factory reset: the agent stops, the account and the door code
// are forgotten, and nothing is kept on disk again before the reboot that
// follows. A ring in between must not write this home's account back.
func (ic *Intercom) Forget() {
	if !ic.cfg.Available {
		return
	}
	ic.applyMu.Lock()
	defer ic.applyMu.Unlock()
	ic.mu.Lock()
	ic.s = settings{}
	ic.agent = agentStatus{}
	ic.forgotten = true
	ic.mu.Unlock()
	if err := ic.cfg.SetUnit(false); err != nil {
		log.Printf("intercom: factory reset: %v", err)
	}
	ic.notify()
}

// save keeps the settings for the daemon (SettingsFile) and for the agent's
// next start (EnvFile, its EnvironmentFile). Both hold the SIP password, so
// both are the daemon's alone; systemd reads EnvFile as root.
func (ic *Intercom) save() {
	ic.mu.Lock()
	s := ic.s
	forgotten := ic.forgotten
	ic.mu.Unlock()
	if forgotten {
		return
	}
	b, _ := json.Marshal(s)
	if ic.cfg.WriteQuickDial != nil {
		// Always written, `[]` when empty, so the dialer never reads a stale list.
		q, _ := json.Marshal(append([]QuickDialEntry{}, s.QuickDial...))
		if err := ic.cfg.WriteQuickDial(ic.cfg.QuickDialFile, append(q, '\n')); err != nil {
			log.Printf("intercom: save: %v", err)
		}
	}
	if err := ic.cfg.WriteFile(ic.cfg.SettingsFile, append(b, '\n'), 0o600); err != nil {
		log.Printf("intercom: save: %v", err)
	}
	// Single-quoted, so systemd takes every character literally; validate
	// keeps quotes and backslashes out.
	env := fmt.Sprintf("DA_INTERCOM_REGISTRAR='%s'\nDA_INTERCOM_USERNAME='%s'\nDA_INTERCOM_PASSWORD='%s'\nDA_INTERCOM_DOOR_CODE='%s'\nDA_INTERCOM_DOOR_STATION='%s'\n",
		s.Registrar, s.Username, s.Password, s.DoorCode, s.DoorStation)
	if s.Camera != "" {
		env += "DA_INTERCOM_CAMERA='" + s.Camera + "'\n"
	}
	if err := ic.cfg.WriteFile(ic.cfg.EnvFile, []byte(env), 0o600); err != nil {
		log.Printf("intercom: save: %v", err)
	}
}

// Watch follows the agent's state for as long as the daemon runs: Home
// Assistant shows it, and a ring wakes the display.
func (ic *Intercom) Watch() {
	if !ic.cfg.Available {
		return
	}
	for {
		if ic.shouldRun() {
			ic.watchOnce()
		}
		time.Sleep(time.Second)
	}
}

func (ic *Intercom) watchOnce() {
	c, err := net.DialTimeout("unix", ic.cfg.Control, time.Second)
	if err != nil {
		return
	}
	defer c.Close()
	fmt.Fprintln(c, "watch")
	sc := bufio.NewScanner(c)
	for sc.Scan() {
		var st agentStatus
		if err := json.Unmarshal(sc.Bytes(), &st); err != nil || st.State == "" {
			continue
		}
		ic.mu.Lock()
		changed := ic.agent != st
		incoming := st.State == "ringing" && ic.agent.State != "ringing"
		ic.agent = st
		switch {
		case incoming && st.Ring:
			ic.s.Rings++
		case incoming:
			ic.s.Calls++
		}
		onIncoming := ic.onIncoming
		ic.mu.Unlock()
		if incoming {
			ic.save()
			if onIncoming != nil {
				onIncoming()
			}
		}
		if changed {
			ic.notify()
		}
	}
	ic.mu.Lock()
	ic.agent = agentStatus{}
	ic.mu.Unlock()
	ic.notify()
}

// Call is one of the call actions: answer, hangup, door. The agent decides
// whether it makes sense now.
func (ic *Intercom) Call(action string) error {
	switch action {
	case "answer", "hangup", "door":
	default:
		return fmt.Errorf("%w: no call action %q: send answer, hangup or door", ErrBadRequest, action)
	}
	if !ic.cfg.Available {
		return ErrUnavailable
	}
	if !ic.shouldRun() {
		return fmt.Errorf("%w: the intercom is not running", ErrNotNow)
	}
	c, err := net.DialTimeout("unix", ic.cfg.Control, time.Second)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrAgentDown, err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	fmt.Fprintln(c, action)
	reply, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		return fmt.Errorf("%w: %v", ErrAgentDown, err)
	}
	reply = strings.TrimSpace(reply)
	if msg, ok := strings.CutPrefix(reply, "error "); ok {
		return fmt.Errorf("%w: %s", ErrNotNow, msg)
	}
	if reply != "ok" {
		return fmt.Errorf("%w: unexpected reply %q", ErrAgentDown, reply)
	}
	return nil
}
