package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

// Voice is the voice assistant app (modules/core/voice.nix, docs/adr/0018) as
// Home Assistant sees it: a switch, the wake word and its sensitivity, the
// agent's live state, and the Wyoming tunnel to the agent.
//
// Like Sendspin, on/off is StartUnit/StopUnit of a unit no target wants, and
// the choice is kept here and applied by Reconcile at daemon start. The wake
// word and sensitivity are kept here too, so they can be changed while the
// agent is off: the agent reads them from voiceEnvFile when it starts, and is
// told over its control socket when it is running.
//
// The daemon never opens the microphone. The tunnel copies bytes between Home
// Assistant's connection and the agent's Wyoming socket, and nothing else.
type Voice struct {
	mu          sync.Mutex
	available   bool
	on          bool
	wakeWord    string
	sensitivity float64
	wakeWords   []VoiceWakeWord
	defaultWake string
	agentState  string   // from the agent's control socket; "" while not connected
	tunnel      net.Conn // the agent's side of the open tunnel, nil when there is none
	stopFailed  bool     // systemd refused the last stop, so the agent may still be running
	observer    func()

	// Called when the agent starts listening, to wake the display. Set by the
	// hub.
	onListening func()

	// systemd, replaceable in tests.
	setUnit   func(on bool) error
	unitState func() (string, error)

	socket, control string
}

// VoiceWakeWord is one wake word the build ships, as voice.nix lists it.
type VoiceWakeWord struct {
	ID        string   `json:"id"`
	Phrase    string   `json:"phrase"`
	Languages []string `json:"languages"`
}

// voiceState is the snapshot's voice section.
type voiceState struct {
	On          bool            `json:"on"`
	State       string          `json:"state"`
	WakeWord    string          `json:"wake_word"`
	WakeWords   []VoiceWakeWord `json:"wake_words"`
	Sensitivity float64         `json:"sensitivity"`
}

// voiceUnit must match modules/core/voice.nix and its polkit rule.
const voiceUnit = "da-voice-agent.service"

// maxVoiceSensitivity bounds the offset to the wake word model's cutoff, as
// da-wakeword's --cutoff-offset does.
const maxVoiceSensitivity = 0.5

var (
	errVoiceUnavailable = errors.New("the voice assistant is not part of this build")
	errBadRequest       = errors.New("bad request")
)

type voiceSettings struct {
	On          bool    `json:"on"`
	WakeWord    string  `json:"wake_word"`
	Sensitivity float64 `json:"sensitivity"`
}

// NewVoice reads what the build ships from the environment voice.nix sets on
// the daemon, and the settings kept from before. Everything is off on a fresh
// device: a microphone is never on because of a default.
func NewVoice() *Voice {
	v := &Voice{
		available:   os.Getenv("DASHBOARD_ASSISTANT_VOICE") == "1",
		defaultWake: os.Getenv("DASHBOARD_ASSISTANT_VOICE_DEFAULT_WAKE_WORD"),
		socket:      envOr("DASHBOARD_ASSISTANT_VOICE_SOCKET", "/run/da-voice/wyoming.sock"),
		control:     envOr("DASHBOARD_ASSISTANT_VOICE_CONTROL", "/run/da-voice/control.sock"),
		setUnit:     func(on bool) error { return setUnitActive(voiceUnit, on) },
		unitState:   func() (string, error) { return unitActiveState(voiceUnit) },
	}
	if !v.available {
		return v
	}
	if b, err := os.ReadFile(os.Getenv("DASHBOARD_ASSISTANT_VOICE_WAKE_WORDS")); err != nil {
		log.Printf("voice: wake words: %v", err)
	} else if err := json.Unmarshal(b, &v.wakeWords); err != nil {
		log.Printf("voice: wake words: %v", err)
	}
	v.wakeWord = v.defaultWake

	var s voiceSettings
	if b, err := os.ReadFile(voiceFile); err == nil {
		if err := json.Unmarshal(b, &s); err != nil {
			log.Printf("voice: %s: %v", voiceFile, err)
		}
	}
	v.on = s.On
	// A wake word a newer build no longer ships falls back to the default.
	if v.hasWakeWord(s.WakeWord) {
		v.wakeWord = s.WakeWord
	}
	if s.Sensitivity >= -maxVoiceSensitivity && s.Sensitivity <= maxVoiceSensitivity {
		v.sensitivity = s.Sensitivity
	}
	return v
}

func (v *Voice) hasWakeWord(id string) bool {
	return slices.ContainsFunc(v.wakeWords, func(w VoiceWakeWord) bool { return w.ID == id })
}

// SetObserver registers a callback fired (outside the lock) after any change.
func (v *Voice) SetObserver(f func()) {
	v.mu.Lock()
	v.observer = f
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
func (v *Voice) Available() bool { return v.available }

// On reports the switch.
func (v *Voice) On() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.on
}

// Snapshot is the snapshot's voice section.
func (v *Voice) Snapshot() voiceState {
	v.mu.Lock()
	s := voiceState{
		On:          v.on,
		WakeWord:    v.wakeWord,
		WakeWords:   slices.Clone(v.wakeWords),
		Sensitivity: v.sensitivity,
		State:       v.agentState,
	}
	stopFailed := v.stopFailed
	v.mu.Unlock()
	if s.WakeWords == nil {
		s.WakeWords = []VoiceWakeWord{}
	}
	switch {
	case !s.On && stopFailed:
		// Switched off, but systemd refused to stop the agent: not "off" while
		// it may still be recording.
		s.State = "error"
	case !s.On:
		s.State = "off"
	case s.State == "":
		// Starting, or not running: the agent has not said yet.
		s.State = "idle"
		if unit, err := v.unitState(); err == nil && unit == "failed" {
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
	if !v.available {
		return errVoiceUnavailable
	}
	err := v.setUnit(on)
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
	if !v.hasWakeWord(id) {
		return fmt.Errorf("%w: no wake word %q", errBadRequest, id)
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
	if s < -maxVoiceSensitivity || s > maxVoiceSensitivity {
		return fmt.Errorf("%w: sensitivity must be between -%v and %v", errBadRequest, maxVoiceSensitivity, maxVoiceSensitivity)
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
	if !v.available {
		return
	}
	if err := v.setUnit(v.On()); err != nil {
		log.Printf("voice: reconcile: %v", err)
	}
}

// save keeps the settings for the daemon (voiceFile) and for the agent's next
// start (voiceEnvFile, its EnvironmentFile). Best-effort, like saveSendspin.
func (v *Voice) save() {
	v.mu.Lock()
	s := voiceSettings{On: v.on, WakeWord: v.wakeWord, Sensitivity: v.sensitivity}
	v.mu.Unlock()
	b, _ := json.Marshal(s)
	if err := writeAtomic(voiceFile, append(b, '\n'), 0o644); err != nil {
		log.Printf("voice: save: %v", err)
	}
	env := fmt.Sprintf("DA_VOICE_WAKE_WORD=%s\nDA_VOICE_SENSITIVITY=%s\n", s.WakeWord, strconv.FormatFloat(s.Sensitivity, 'f', -1, 64))
	if err := writeAtomic(voiceEnvFile, []byte(env), 0o644); err != nil {
		log.Printf("voice: save: %v", err)
	}
}

// tell sends a command to the running agent. Not running is fine: it reads the
// settings when it starts.
func (v *Voice) tell(cmd string) {
	if !v.On() {
		return
	}
	c, err := net.DialTimeout("unix", v.control, time.Second)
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
	if !v.available {
		return
	}
	for {
		if v.On() {
			v.watchOnce()
		}
		time.Sleep(time.Second)
	}
}

func (v *Voice) watchOnce() {
	c, err := net.DialTimeout("unix", v.control, time.Second)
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

// openTunnel claims the one tunnel there may be and dials the agent.
func (v *Voice) openTunnel() (net.Conn, int, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	switch {
	case !v.on:
		return nil, http.StatusServiceUnavailable, errors.New("the voice assistant is switched off")
	case v.tunnel != nil:
		return nil, http.StatusConflict, errors.New("a voice tunnel is already open")
	}
	agent, err := net.DialTimeout("unix", v.socket, 2*time.Second)
	if err != nil {
		return nil, http.StatusServiceUnavailable, fmt.Errorf("the voice agent is not reachable: %w", err)
	}
	v.tunnel = agent
	return agent, 0, nil
}

func (v *Voice) closeTunnel() {
	v.mu.Lock()
	v.tunnel = nil
	v.mu.Unlock()
}

// handleVoice: POST changes the settings ({"on"}, {"wake_word"},
// {"sensitivity"}, any of them) and answers with the snapshot. GET with
// `Connection: Upgrade` and `Upgrade: wyoming` is the Wyoming tunnel to the
// agent (docs/adr/0018).
func (h *HAHub) handleVoice(w http.ResponseWriter, r *http.Request) {
	if h.voice == nil || !h.voice.Available() {
		http.Error(w, errVoiceUnavailable.Error(), http.StatusNotFound)
		return
	}
	if r.Method == http.MethodGet {
		h.handleVoiceTunnel(w, r)
		return
	}
	if !requirePost(w, r) {
		return
	}
	// Like the tunnel: whoever could switch the microphone on over the
	// cleartext listener could have read the token off the wire too.
	if r.TLS == nil {
		http.Error(w, "the voice assistant is only set over TLS", http.StatusForbidden)
		return
	}
	var req struct {
		On          *bool    `json:"on"`
		WakeWord    *string  `json:"wake_word"`
		Sensitivity *float64 `json:"sensitivity"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.On == nil && req.WakeWord == nil && req.Sensitivity == nil {
		http.Error(w, "nothing to set: send on, wake_word or sensitivity", http.StatusBadRequest)
		return
	}
	// Check everything before changing anything.
	if req.WakeWord != nil && !h.voice.hasWakeWord(*req.WakeWord) {
		http.Error(w, fmt.Sprintf("no wake word %q", *req.WakeWord), http.StatusBadRequest)
		return
	}
	if s := req.Sensitivity; s != nil && (*s < -maxVoiceSensitivity || *s > maxVoiceSensitivity) {
		http.Error(w, fmt.Sprintf("sensitivity must be between -%v and %v", maxVoiceSensitivity, maxVoiceSensitivity), http.StatusBadRequest)
		return
	}
	if req.WakeWord != nil {
		h.voice.SetWakeWord(*req.WakeWord)
	}
	if req.Sensitivity != nil {
		h.voice.SetSensitivity(*req.Sensitivity)
	}
	if req.On != nil {
		if err := h.voice.Set(*req.On); err != nil {
			writeErr(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, h.snapshot())
}

func headerHasToken(h http.Header, name, token string) bool {
	for _, v := range h.Values(name) {
		for _, t := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(t), token) {
				return true
			}
		}
	}
	return false
}

// handleVoiceTunnel answers 101 and copies bytes both ways between Home
// Assistant and the agent's Wyoming socket until either side closes.
func (h *HAHub) handleVoiceTunnel(w http.ResponseWriter, r *http.Request) {
	if !headerHasToken(r.Header, "Connection", "upgrade") || !headerHasToken(r.Header, "Upgrade", "wyoming") {
		w.Header().Set("Upgrade", "wyoming")
		w.Header().Set("Connection", "Upgrade")
		http.Error(w, "the voice tunnel needs Connection: Upgrade and Upgrade: wyoming", http.StatusUpgradeRequired)
		return
	}
	// The microphone never crosses the network in the clear: the cleartext
	// listener, kept for older integrations, has no tunnel.
	if r.TLS == nil {
		http.Error(w, "the voice tunnel is only served over TLS", http.StatusForbidden)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "this connection cannot be upgraded", http.StatusInternalServerError)
		return
	}
	agent, code, err := h.voice.openTunnel()
	if err != nil {
		http.Error(w, err.Error(), code)
		return
	}
	defer h.voice.closeTunnel()
	defer agent.Close()

	conn, rw, err := hj.Hijack()
	if err != nil {
		log.Printf("voice: tunnel: %v", err)
		return
	}
	defer conn.Close()
	// The server's header timeout may have left a deadline behind.
	conn.SetDeadline(time.Time{})
	if _, err := io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: wyoming\r\n\r\n"); err != nil {
		return
	}
	log.Printf("voice: tunnel open from %s", r.RemoteAddr)

	done := make(chan struct{}, 2)
	go func() {
		// rw.Reader first: Home Assistant may have sent bytes behind the
		// request that the server already read.
		io.Copy(agent, rw.Reader)
		done <- struct{}{}
	}()
	go func() {
		io.Copy(conn, agent)
		done <- struct{}{}
	}()
	<-done
	log.Printf("voice: tunnel from %s closed", r.RemoteAddr)
}
