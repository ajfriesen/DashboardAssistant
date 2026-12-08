package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"dashboard-assistant-licensed/voice"
)

// Voice is the voice assistant app. It lives in licensed/voice, under its own
// license (licensed/LICENSE.md); this file only wires it to the daemon and
// serves it on the device API (docs/adr/0018).
type Voice = voice.Voice

// NewVoice reads what the build ships from the environment voice.nix sets on
// the daemon.
// licensed is the license check (licensed/license): whether the device's
// license covers the voice assistant.
func NewVoice(licensed func() bool) *Voice {
	return newVoice(
		func(on bool) error { return setUnitActive(voice.Unit, on) },
		func() (string, error) { return unitActiveState(voice.Unit) },
		licensed,
	)
}

// newVoice is NewVoice with systemd replaceable, for tests.
func newVoice(setUnit func(bool) error, unitState func() (string, error), licensed func() bool) *Voice {
	return voice.New(voice.Config{
		Available:     os.Getenv("DASHBOARD_ASSISTANT_VOICE") == "1",
		DefaultWake:   os.Getenv("DASHBOARD_ASSISTANT_VOICE_DEFAULT_WAKE_WORD"),
		WakeWordsFile: os.Getenv("DASHBOARD_ASSISTANT_VOICE_WAKE_WORDS"),
		Socket:        envOr("DASHBOARD_ASSISTANT_VOICE_SOCKET", "/run/da-voice/wyoming.sock"),
		Control:       envOr("DASHBOARD_ASSISTANT_VOICE_CONTROL", "/run/da-voice/control.sock"),
		SettingsFile:  voiceFile,
		EnvFile:       voiceEnvFile,
		SetUnit:       setUnit,
		UnitState:     unitState,
		WriteFile:     writeAtomic,
		Licensed:      licensed,
	})
}

// handleVoice: POST changes the settings ({"on"}, {"wake_word"},
// {"sensitivity"}, any of them) and answers with the snapshot. GET with
// `Connection: Upgrade` and `Upgrade: wyoming` is the Wyoming tunnel to the
// agent (docs/adr/0018).
func (h *HAHub) handleVoice(w http.ResponseWriter, r *http.Request) {
	if h.voice == nil || !h.voice.Available() {
		http.Error(w, voice.ErrUnavailable.Error(), http.StatusNotFound)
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
	if req.WakeWord != nil && !h.voice.HasWakeWord(*req.WakeWord) {
		http.Error(w, fmt.Sprintf("no wake word %q", *req.WakeWord), http.StatusBadRequest)
		return
	}
	if s := req.Sensitivity; s != nil && (*s < -voice.MaxSensitivity || *s > voice.MaxSensitivity) {
		http.Error(w, fmt.Sprintf("sensitivity must be between -%v and %v", voice.MaxSensitivity, voice.MaxSensitivity), http.StatusBadRequest)
		return
	}
	if req.WakeWord != nil {
		h.voice.SetWakeWord(*req.WakeWord)
	}
	if req.Sensitivity != nil {
		h.voice.SetSensitivity(*req.Sensitivity)
	}
	if req.On != nil {
		if err := h.voice.Set(*req.On); errors.Is(err, voice.ErrNotLicensed) {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		} else if err != nil {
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
	agent, code, err := h.voice.OpenTunnel()
	if err != nil {
		http.Error(w, err.Error(), code)
		return
	}
	defer h.voice.CloseTunnel()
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
