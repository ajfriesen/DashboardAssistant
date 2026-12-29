package main

import (
	"errors"
	"log"
	"net/http"
	"os"
	"os/user"
	"strconv"

	"dashboard-assistant-licensed/intercom"
)

// Intercom is the intercom app. It lives in licensed/intercom, under its own
// license (licensed/LICENSE.md); this file only wires it to the daemon and
// serves it on the device API (docs/adr/0023).
type Intercom = intercom.Intercom

// NewIntercom reads whether the build ships the intercom from the environment
// intercom.nix sets on the daemon. licensed is the license check
// (licensed/license): whether the device is licensed.
func NewIntercom(licensed func() bool) *Intercom {
	return newIntercom(
		func(on bool) error { return setUnitActive(intercom.Unit, on) },
		func() (string, error) { return unitActiveState(intercom.Unit) },
		licensed,
	)
}

// newIntercom is NewIntercom with systemd replaceable, for tests.
func newIntercom(setUnit func(bool) error, unitState func() (string, error), licensed func() bool) *Intercom {
	return intercom.New(intercom.Config{
		Available:      os.Getenv("DASHBOARD_ASSISTANT_INTERCOM") == "1",
		Control:        envOr("DASHBOARD_ASSISTANT_INTERCOM_CONTROL", "/run/da-intercom/control.sock"),
		SettingsFile:   intercomFile,
		EnvFile:        intercomEnvFile,
		SetUnit:        setUnit,
		UnitState:      unitState,
		WriteFile:      writeAtomic,
		QuickDialFile:  quickDialFile,
		WriteQuickDial: writeQuickDial,
		Licensed:       licensed,
	})
}

// writeQuickDial keeps the quick-dial list where the dialer, which runs as
// the kiosk user, can read it: 0640, group intercom-control (licensed/
// intercom.nix). Without that group the file stays the daemon's own group's.
func writeQuickDial(path string, data []byte) error {
	if err := writeAtomic(path, data, 0o640); err != nil {
		return err
	}
	g, err := user.LookupGroup("intercom-control")
	if err != nil {
		log.Printf("intercom: quick dial: %v: the dialer may not read %s", err, path)
		return nil
	}
	gid, err := strconv.Atoi(g.Gid)
	if err != nil {
		return nil
	}
	return os.Chown(path, -1, gid)
}

// intercomOverTLS refuses the cleartext listener: whoever could set the
// account or answer a call there could have read the token off the wire, and
// could then listen in through the device's microphone.
func (h *HAHub) intercomOverTLS(w http.ResponseWriter, r *http.Request) bool {
	if h.intercom == nil || !h.intercom.Available() {
		http.Error(w, intercom.ErrUnavailable.Error(), http.StatusNotFound)
		return false
	}
	if !requirePost(w, r) {
		return false
	}
	if r.TLS == nil {
		http.Error(w, "the intercom is only set over TLS", http.StatusForbidden)
		return false
	}
	return true
}

// handleIntercom: POST changes the settings ({"on"}, {"registrar"},
// {"username"}, {"password"}, {"door_code"}, {"door_station"}, {"quick_dial": [{"name","number"}]}, any of
// them)
// and answers with the snapshot.
func (h *HAHub) handleIntercom(w http.ResponseWriter, r *http.Request) {
	if !h.intercomOverTLS(w, r) {
		return
	}
	var req intercom.Change
	if !decodeJSON(w, r, &req) {
		return
	}
	if !intercomError(w, h.intercom.Apply(req)) {
		return
	}
	writeJSON(w, http.StatusOK, h.snapshot())
}

// handleIntercomCall: POST {"action": "answer"|"hangup"|"door"} acts on the
// call and answers with the snapshot.
func (h *HAHub) handleIntercomCall(w http.ResponseWriter, r *http.Request) {
	if !h.intercomOverTLS(w, r) {
		return
	}
	var req struct {
		Action string `json:"action"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if !intercomError(w, h.intercom.Call(req.Action)) {
		return
	}
	writeJSON(w, http.StatusOK, h.snapshot())
}

// intercomError answers an error with its status, and reports whether there
// was none.
func intercomError(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, intercom.ErrBadRequest):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, intercom.ErrNotLicensed):
		http.Error(w, err.Error(), http.StatusForbidden)
	case errors.Is(err, intercom.ErrNotNow):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, intercom.ErrAgentDown):
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
	default:
		writeErr(w, err)
	}
	return false
}
