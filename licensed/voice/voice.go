// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

// Package voice is the voice assistant app (licensed/voice.nix, docs/adr/0018)
// as the daemon serves it to Home Assistant: a switch, the wake word and its
// sensitivity, the agent's live state, and the agent's end of the Wyoming
// tunnel.
package voice

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Unit is the agent's systemd unit; it must match licensed/voice.nix and its
// polkit rule.
const Unit = "da-voice-agent.service"

// MaxSensitivity bounds the offset to the wake word model's cutoff, as
// da-wakeword's --cutoff-offset does.
const MaxSensitivity = 0.5

var (
	ErrUnavailable = errors.New("the voice assistant is not part of this build")
	ErrBadRequest  = errors.New("bad request")
	ErrNotLicensed = errors.New("the voice assistant needs a license for this device")
)

// WakeWord is one wake word the build ships, as voice.nix lists it.
type WakeWord struct {
	ID        string   `json:"id"`
	Phrase    string   `json:"phrase"`
	Languages []string `json:"languages"`
}

// State is the snapshot's voice section.
type State struct {
	On          bool       `json:"on"`
	State       string     `json:"state"`
	WakeWord    string     `json:"wake_word"`
	WakeWords   []WakeWord `json:"wake_words"`
	Sensitivity float64    `json:"sensitivity"`
	Licensed    bool       `json:"licensed"`
}

// Config is what the daemon hands over: what the build ships, where things
// are kept, and how to reach systemd.
type Config struct {
	Available     bool   // the build ships the voice assistant
	DefaultWake   string // wake word id until one is picked
	WakeWordsFile string // JSON list of WakeWord, written by voice.nix
	Socket        string // the agent's Wyoming socket
	Control       string // the agent's control socket
	SettingsFile  string // the daemon's copy of the settings
	EnvFile       string // the agent's EnvironmentFile

	SetUnit   func(on bool) error
	UnitState func() (string, error)
	WriteFile func(path string, data []byte, mode os.FileMode) error

	// Licensed reports whether the device's license covers the voice
	// assistant (licensed/license). nil is never licensed.
	Licensed func() bool
}

// Voice holds the settings and follows the agent.
//
// Like Sendspin, on/off is StartUnit/StopUnit of a unit no target wants, and
// the choice is kept here and applied by Reconcile at daemon start. The wake
// word and sensitivity are kept here too, so they can be changed while the
// agent is off: the agent reads them from EnvFile when it starts, and is told
// over its control socket when it is running.
//
// The daemon never opens the microphone. The tunnel copies bytes between Home
// Assistant's connection and the agent's Wyoming socket, and nothing else.
type Voice struct {
	cfg Config

	mu          sync.Mutex
	on          bool
	wakeWord    string
	sensitivity float64
	wakeWords   []WakeWord
	agentState  string   // from the agent's control socket; "" while not connected
	tunnel      net.Conn // the agent's side of the open tunnel, nil when there is none
	stopFailed  bool     // systemd refused the last stop, so the agent may still be running
	observer    func()
	onListening func()
}

type settings struct {
	On          bool    `json:"on"`
	WakeWord    string  `json:"wake_word"`
	Sensitivity float64 `json:"sensitivity"`
}

// New reads the wake words the build ships and the settings kept from before.
// Everything is off on a fresh device: a microphone is never on because of a
// default.
func New(cfg Config) *Voice {
	v := &Voice{cfg: cfg}
	if !cfg.Available {
		return v
	}
	if b, err := os.ReadFile(cfg.WakeWordsFile); err != nil {
		log.Printf("voice: wake words: %v", err)
	} else if err := json.Unmarshal(b, &v.wakeWords); err != nil {
		log.Printf("voice: wake words: %v", err)
	}
	v.wakeWord = cfg.DefaultWake

	var s settings
	if b, err := os.ReadFile(cfg.SettingsFile); err == nil {
		if err := json.Unmarshal(b, &s); err != nil {
			log.Printf("voice: %s: %v", cfg.SettingsFile, err)
		}
	}
	v.on = s.On
	// A wake word a newer build no longer ships falls back to the default.
	if v.HasWakeWord(s.WakeWord) {
		v.wakeWord = s.WakeWord
	}
	if s.Sensitivity >= -MaxSensitivity && s.Sensitivity <= MaxSensitivity {
		v.sensitivity = s.Sensitivity
	}
	return v
}

// HasWakeWord reports whether the build ships the wake word id.
func (v *Voice) HasWakeWord(id string) bool {
	return slices.ContainsFunc(v.wakeWords, func(w WakeWord) bool { return w.ID == id })
}

// SetObserver registers a callback fired (outside the lock) after any change.
func (v *Voice) SetObserver(f func()) {
	v.mu.Lock()
	v.observer = f
	v.mu.Unlock()
}

// SetOnListening registers a callback fired when the agent starts listening.
func (v *Voice) SetOnListening(f func()) {
	v.mu.Lock()
	v.onListening = f
	v.mu.Unlock()
}

func (v *Voice) notify() {
	v.mu.Lock()
	obs := v.observer
	v.mu.Unlock()
	if obs != nil {
		obs()
	}
}

// Available reports whether this build ships the voice assistant.
func (v *Voice) Available() bool { return v.cfg.Available }

// On reports the switch.
func (v *Voice) On() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.on
}

// Snapshot is the snapshot's voice section.
func (v *Voice) Snapshot() State {
	v.mu.Lock()
	s := State{
		On:          v.on,
		WakeWord:    v.wakeWord,
		WakeWords:   slices.Clone(v.wakeWords),
		Sensitivity: v.sensitivity,
		State:       v.agentState,
	}
	stopFailed := v.stopFailed
	v.mu.Unlock()
	s.Licensed = v.licensed()
	if s.WakeWords == nil {
		s.WakeWords = []WakeWord{}
	}
	switch {
	case !s.On && stopFailed:
		// Switched off, but systemd refused to stop the agent: not "off" while
		// it may still be recording.
		s.State = "error"
	case !s.On:
		s.State = "off"
	case !s.Licensed:
		// Switched on, but the agent is stopped until there is a license.
		s.State = "unlicensed"
	case s.State == "":
		// Starting, or not running: the agent has not said yet.
		s.State = "idle"
		if unit, err := v.cfg.UnitState(); err == nil && unit == "failed" {
			s.State = "error"
		}
	}
	return s
}

// Set starts or stops the agent and keeps the choice. The choice is kept even
// if systemd refuses, as for Sendspin, and the error still goes back.
//
// Switching off closes an open tunnel whatever systemd says, so the
// microphone stops reaching Home Assistant even if the agent keeps running.
func (v *Voice) Set(on bool) error {
	if !v.cfg.Available {
		return ErrUnavailable
	}
	if on && !v.licensed() {
		return ErrNotLicensed
	}
	err := v.cfg.SetUnit(on)
	v.mu.Lock()
	v.on = on
	v.stopFailed = !on && err != nil
	var tunnel net.Conn
	if !on {
		v.agentState = ""
		tunnel = v.tunnel
	}
	v.mu.Unlock()
	if tunnel != nil {
		tunnel.Close()
	}
	v.save()
	v.notify()
	return err
}

// SetWakeWord picks one of the wake words the build ships.
func (v *Voice) SetWakeWord(id string) error {
	if !v.HasWakeWord(id) {
		return fmt.Errorf("%w: no wake word %q", ErrBadRequest, id)
	}
	v.mu.Lock()
	v.wakeWord = id
	v.mu.Unlock()
	v.save()
	v.tell("wake-word " + id)
	v.notify()
	return nil
}

// SetSensitivity sets the offset to the wake word model's probability cutoff.
func (v *Voice) SetSensitivity(s float64) error {
	if s < -MaxSensitivity || s > MaxSensitivity {
		return fmt.Errorf("%w: sensitivity must be between -%v and %v", ErrBadRequest, MaxSensitivity, MaxSensitivity)
	}
	v.mu.Lock()
	v.sensitivity = s
	v.mu.Unlock()
	v.save()
	v.tell("sensitivity " + strconv.FormatFloat(s, 'f', -1, 64))
	v.notify()
	return nil
}

// Reconcile applies the kept on/off at daemon start; nothing else starts the
// agent.
func (v *Voice) Reconcile() {
	if !v.cfg.Available {
		return
	}
	if err := v.cfg.SetUnit(v.On() && v.licensed()); err != nil {
		log.Printf("voice: reconcile: %v", err)
	}
}

// save keeps the settings for the daemon (SettingsFile) and for the agent's
// next start (EnvFile, its EnvironmentFile). Best-effort, like saveSendspin.
func (v *Voice) save() {
	v.mu.Lock()
	s := settings{On: v.on, WakeWord: v.wakeWord, Sensitivity: v.sensitivity}
	v.mu.Unlock()
	b, _ := json.Marshal(s)
	if err := v.cfg.WriteFile(v.cfg.SettingsFile, append(b, '\n'), 0o644); err != nil {
		log.Printf("voice: save: %v", err)
	}
	env := fmt.Sprintf("DA_VOICE_WAKE_WORD=%s\nDA_VOICE_SENSITIVITY=%s\n", s.WakeWord, strconv.FormatFloat(s.Sensitivity, 'f', -1, 64))
	if err := v.cfg.WriteFile(v.cfg.EnvFile, []byte(env), 0o644); err != nil {
		log.Printf("voice: save: %v", err)
	}
}

// tell sends a command to the running agent. Not running is fine: it reads the
// settings when it starts.
func (v *Voice) tell(cmd string) {
	if !v.On() {
		return
	}
	c, err := net.DialTimeout("unix", v.cfg.Control, time.Second)
	if err != nil {
		return
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	fmt.Fprintln(c, cmd)
	reply, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		log.Printf("voice: %s: %v", cmd, err)
	} else if msg, ok := strings.CutPrefix(strings.TrimSpace(reply), "error "); ok {
		log.Printf("voice: %s: %s", cmd, msg)
	}
}

// Watch follows the agent's state for as long as the daemon runs: Home
// Assistant shows it, and listening wakes the display.
func (v *Voice) Watch() {
	if !v.cfg.Available {
		return
	}
	for {
		if v.On() && v.licensed() {
			v.watchOnce()
		}
		time.Sleep(time.Second)
	}
}

func (v *Voice) watchOnce() {
	c, err := net.DialTimeout("unix", v.cfg.Control, time.Second)
	if err != nil {
		return
	}
	defer c.Close()
	fmt.Fprintln(c, "watch")
	sc := bufio.NewScanner(c)
	for sc.Scan() {
		state, ok := strings.CutPrefix(sc.Text(), "state ")
		if !ok {
			continue
		}
		v.mu.Lock()
		changed := v.agentState != state
		v.agentState = state
		wake := v.onListening
		v.mu.Unlock()
		if state == "listening" && wake != nil {
			wake()
		}
		if changed {
			v.notify()
		}
	}
	v.mu.Lock()
	v.agentState = ""
	v.mu.Unlock()
	v.notify()
}

// OpenTunnel claims the one tunnel there may be and dials the agent. On
// failure it returns the HTTP status to answer with.
func (v *Voice) OpenTunnel() (net.Conn, int, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	switch {
	case !v.on:
		return nil, http.StatusServiceUnavailable, errors.New("the voice assistant is switched off")
	case !v.licensed():
		return nil, http.StatusForbidden, ErrNotLicensed
	case v.tunnel != nil:
		return nil, http.StatusConflict, errors.New("a voice tunnel is already open")
	}
	agent, err := net.DialTimeout("unix", v.cfg.Socket, 2*time.Second)
	if err != nil {
		return nil, http.StatusServiceUnavailable, fmt.Errorf("the voice agent is not reachable: %w", err)
	}
	v.tunnel = agent
	return agent, 0, nil
}

// licensed asks the license check; no check is no license.
func (v *Voice) licensed() bool {
	return v.cfg.Licensed != nil && v.cfg.Licensed()
}

// LicenseChanged is called when the license changes: the agent runs while the
// switch is on and the license covers it, and stops when the license goes. The
// switch stays as it is, so the agent comes back with the license.
func (v *Voice) LicenseChanged() {
	if !v.cfg.Available || !v.On() {
		v.notify()
		return
	}
	ok := v.licensed()
	if err := v.cfg.SetUnit(ok); err != nil {
		log.Printf("voice: license changed: %v", err)
	}
	if !ok {
		v.mu.Lock()
		v.agentState = ""
		tunnel := v.tunnel
		v.mu.Unlock()
		if tunnel != nil {
			tunnel.Close()
		}
	}
	v.notify()
}

// CloseTunnel frees the tunnel for the next one.
func (v *Voice) CloseTunnel() {
	v.mu.Lock()
	v.tunnel = nil
	v.mu.Unlock()
}
